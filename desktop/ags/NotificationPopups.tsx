import app from "ags/gtk4/app"
import { Astal, Gtk } from "ags/gtk4"
import AstalNotifd from "gi://AstalNotifd"
import Notification from "./Notification"
import GLib from "gi://GLib"
import { createBinding, For, createState, onCleanup } from "ags"

// How long a popup stays when its app does not say. Urgent ones wait for the person.
const SHOWN_MS = 7000

export default function NotificationPopups() {
  const monitors = createBinding(app, "monitors")
  const notifd = AstalNotifd.get_default()
  const [notifications, setNotifications] = createState(
    new Array<AstalNotifd.Notification>(),
  )

  const notifiedHandler = notifd.connect("notified", (_, id, replaced) => {
    const notification = notifd.get_notification(id)
    if (!notification) return
    if (replaced && notifications.peek().some((n) => n.id === id)) {
      setNotifications((ns) => ns.map((n) => (n.id === id ? notification : n)))
    } else {
      setNotifications((ns) => [notification, ...ns])
    }
    hideLater(notification)
  })

  // A popup that has been seen leaves the screen; the notification itself stays.
  function hideLater(notification: AstalNotifd.Notification) {
    if (notification.urgency === AstalNotifd.Urgency.CRITICAL) return
    const ms = notification.expireTimeout > 0 ? notification.expireTimeout : SHOWN_MS
    GLib.timeout_add(GLib.PRIORITY_DEFAULT, ms, () => {
      setNotifications((ns) => ns.filter((n) => n !== notification))
      return GLib.SOURCE_REMOVE
    })
  }

  const resolvedHandler = notifd.connect("resolved", (_, id) => {
    setNotifications((ns) => ns.filter((n) => n.id !== id))
  })

  onCleanup(() => {
    notifd.disconnect(notifiedHandler)
    notifd.disconnect(resolvedHandler)
  })

  return (
    <For each={monitors}>
      {(monitor) => (
        <window
          $={(self) => onCleanup(() => self.destroy())}
          class="NotificationPopups"
          name={`notifications-${monitor.connector}`}
          gdkmonitor={monitor}
          visible={notifications((ns) => ns.length > 0)}
          anchor={Astal.WindowAnchor.TOP | Astal.WindowAnchor.RIGHT}
          exclusivity={Astal.Exclusivity.NORMAL}
          application={app}
        >
          <box
            orientation={Gtk.Orientation.VERTICAL}
            spacing={8}
          >
            <For each={notifications}>
              {(notification) => <Notification notification={notification} />}
            </For>
          </box>
        </window>
      )}
    </For>
  )
}
