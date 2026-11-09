#!/usr/bin/env python3
"""CodaLinux ESP + OS-A + OS-B + data size planner.

Disk sizes are in bytes. Output sizes are in whole mebibytes so sgdisk
can consume them as `+NMiB`.
"""
from __future__ import annotations

import argparse
import json
import shutil
import subprocess
import sys

# GPT + alignment slack reserved at the end of the disk.
GPT_SLACK_MIB = 4

# A/B each hold one complete Arch-based Coda system. ESP stays 1 GiB.
ESP_MIB = 1024
SLOT_FLOOR_MIB = 12288
SLOT_PREFERRED_MIB = 12288
DATA_FLOOR_MIB = 8192

# Rounded up from 1 + 12 + 12 + 8 GiB plus GPT/alignment slack.
MINIMUM_DISK_MIB = 34 * 1024


def mib(n: int) -> int:
    return n * 1024 * 1024


def format_mib(n: int) -> str:
    if n >= 1024 and n % 1024 == 0:
        return f"{n // 1024} GiB"
    if n >= 1024:
        return f"{n / 1024:.1f} GiB"
    return f"{n} MiB"


def plan_layout(disk_bytes: int) -> dict | None:
    """Return a layout plan or None if the disk is too small."""
    if disk_bytes < 0:
        return None
    disk_mib = disk_bytes // (1024 * 1024)
    if disk_mib < MINIMUM_DISK_MIB:
        return None

    usable = disk_mib - ESP_MIB - GPT_SLACK_MIB
    # Extra disk goes to persistent data rather than making fixed slots larger.
    if usable >= (2 * SLOT_PREFERRED_MIB) + DATA_FLOOR_MIB:
        slot_mib = SLOT_PREFERRED_MIB
    else:
        slot_mib = SLOT_FLOOR_MIB
    data_mib = usable - (2 * slot_mib)
    if data_mib < DATA_FLOOR_MIB:
        return None

    return {
        "disk_mib": disk_mib,
        "esp_mib": ESP_MIB,
        "slot_a_mib": slot_mib,
        "slot_b_mib": slot_mib,
        "data_mib": data_mib,
        "slack_mib": GPT_SLACK_MIB,
        "minimum_disk_mib": MINIMUM_DISK_MIB,
        "slot_floor_mib": SLOT_FLOOR_MIB,
        "slot_preferred_mib": SLOT_PREFERRED_MIB,
        "data_floor_mib": DATA_FLOOR_MIB,
    }


def explain_too_small(disk_bytes: int) -> str:
    have = disk_bytes // (1024 * 1024)
    return (
        f"disk is too small for ESP + OS-A + OS-B + data: "
        f"have {format_mib(have)} ({have} MiB), "
        f"need at least {format_mib(MINIMUM_DISK_MIB)} "
        f"({MINIMUM_DISK_MIB} MiB; includes {ESP_MIB} MiB ESP + "
        f"{SLOT_FLOOR_MIB} MiB OS-A + {SLOT_FLOOR_MIB} MiB OS-B + "
        f"{DATA_FLOOR_MIB} MiB data + {GPT_SLACK_MIB} MiB GPT slack). "
        f"Each slot contains the complete system (12 GiB floor); data has an "
        f"8 GiB floor. Recommend 64 GiB for QEMU."
    )


def disk_size_bytes(path: str) -> int:
    return int(
        subprocess.check_output(["blockdev", "--getsize64", path], text=True).strip()
    )


def list_disks() -> list[dict]:
    raw = subprocess.check_output(
        [
            "lsblk",
            "-J",
            "-b",
            "-o",
            "NAME,PATH,SIZE,TYPE,MODEL,TRAN,RM,RO,MOUNTPOINTS",
        ],
        text=True,
    )
    data = json.loads(raw)
    out = []
    for dev in data.get("blockdevices", []):
        if dev.get("type") != "disk":
            continue
        out.append(
            {
                "name": dev.get("name"),
                "path": dev.get("path") or f"/dev/{dev.get('name')}",
                "size": int(dev.get("size") or 0),
                "model": (dev.get("model") or "").strip(),
                "tran": dev.get("tran") or "",
                "rm": bool(dev.get("rm")),
                "ro": bool(dev.get("ro")),
                "mountpoints": dev.get("mountpoints") or [],
                "children": dev.get("children") or [],
            }
        )
    return out


def _tree_has_mounts(device: dict) -> bool:
    if any(str(value or "").strip() for value in device.get("mountpoints") or []):
        return True
    return any(_tree_has_mounts(child) for child in device.get("children") or [])


def installation_candidates(disks: list[dict]) -> list[dict]:
    minimum = mib(MINIMUM_DISK_MIB)
    return [
        disk
        for disk in disks
        if disk.get("type", "disk") == "disk"
        and not disk.get("ro")
        and int(disk.get("size") or 0) >= minimum
        and not _tree_has_mounts(disk)
    ]


def print_plan(plan: dict, disk: str | None = None) -> None:
    prefix = f"{disk}: " if disk else ""
    print(f"{prefix}ESP     {format_mib(plan['esp_mib'])}  FAT32  PARTLABEL=coda-esp  /boot")
    print(f"{prefix}OS-A    {format_mib(plan['slot_a_mib'])}  ext4   PARTLABEL=coda-a    /  (complete system)")
    print(f"{prefix}OS-B    {format_mib(plan['slot_b_mib'])}  ext4   PARTLABEL=coda-b    inactive system")
    print(f"{prefix}data    {format_mib(plan['data_mib'])}  ext4   PARTLABEL=coda-data /coda/data + /home /var /srv")


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    sub = parser.add_subparsers(dest="cmd", required=True)

    p_plan = sub.add_parser("plan", help="print a layout for a disk or size")
    p_plan.add_argument("target", help="block device or integer bytes/MiB/GiB")
    p_plan.add_argument("--json", action="store_true")

    p_check = sub.add_parser("check", help="exit 0 if target is large enough")
    p_check.add_argument("target")

    p_list = sub.add_parser("list", help="list disks (lsblk)")
    p_list.add_argument(
        "--installation-candidates",
        action="store_true",
        help="show only writable, unmounted whole disks large enough to install",
    )
    sub.add_parser("minimums", help="print documented size floors")

    args = parser.parse_args(argv)

    if args.cmd == "minimums":
        print(f"minimum_disk_mib={MINIMUM_DISK_MIB}")
        print(f"esp_mib={ESP_MIB}")
        print(f"slot_floor_mib={SLOT_FLOOR_MIB}")
        print(f"slot_preferred_mib={SLOT_PREFERRED_MIB}")
        print(f"data_floor_mib={DATA_FLOOR_MIB}")
        print(f"recommend_qemu=64G")
        return 0

    if args.cmd == "list":
        if shutil.which("lsblk") is None:
            print("lsblk not found", file=sys.stderr)
            return 1
        disks = list_disks()
        if args.installation_candidates:
            disks = installation_candidates(disks)
        for d in disks:
            print(f"{d['path']}\t{d['size']}\t{d['model'] or '(unknown model)'}")
        return 0

    target = args.target
    if target.startswith("/dev/"):
        size = disk_size_bytes(target)
        disk = target
    elif target.endswith("G") or target.endswith("g"):
        size = int(float(target[:-1]) * 1024 * 1024 * 1024)
        disk = None
    elif target.endswith("M") or target.endswith("m"):
        size = int(float(target[:-1]) * 1024 * 1024)
        disk = None
    else:
        size = int(target)
        disk = None

    plan = plan_layout(size)
    if args.cmd == "check":
        if plan is None:
            print(explain_too_small(size), file=sys.stderr)
            return 1
        print_plan(plan, disk)
        return 0

    if plan is None:
        print(explain_too_small(size), file=sys.stderr)
        return 1
    if args.json:
        print(json.dumps(plan, indent=2))
    else:
        print_plan(plan, disk)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
