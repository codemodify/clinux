/* screen-watch: shares the screen through the desktop portal, as an app does, and reads
 * pictures from the PipeWire stream it is given with libpipewire, PipeWire's own library.
 * The desktop test runs it in the machine: it checks our portal and clinux-display's
 * PipeWire source against the real thing. Not shipped.
 *
 *   screen-watch [TYPES [CURSOR]]   TYPES 1 a screen, 2 a window; CURSOR 1 hidden, 2 seen
 *
 * It prints "node N format F size WxH frames K pixel R,G,B" and ends 0 once it has read
 * 10 pictures, else 1 after 20 seconds.
 *
 *   gcc -O2 -o screen-watch screen-watch.c $(pkg-config --cflags --libs libpipewire-0.3 libsystemd)
 */
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <unistd.h>
#include <systemd/sd-bus.h>
#include <pipewire/pipewire.h>
#include <spa/param/video/format-utils.h>

#define PORTAL "org.freedesktop.portal.Desktop"
#define PATH "/org/freedesktop/portal/desktop"
#define CAST "org.freedesktop.portal.ScreenCast"

static sd_bus *bus;
static char answered[256];
static int code = -1;
static sd_bus_message *answer;

static int on_response(sd_bus_message *m, void *data, sd_bus_error *e) {
	(void)data; (void)e;
	if (strcmp(sd_bus_message_get_path(m), answered) != 0)
		return 0;
	uint32_t c;
	if (sd_bus_message_read(m, "u", &c) < 0)
		return 0;
	code = (int)c;
	answer = sd_bus_message_ref(m);
	return 0;
}

/* wait waits for the Response at the path the call returned. */
static int wait_for(sd_bus_message *reply) {
	const char *path;
	if (sd_bus_message_read(reply, "o", &path) < 0)
		return -1;
	snprintf(answered, sizeof answered, "%s", path);
	code = -1;
	for (int i = 0; i < 400 && code < 0; i++) {
		int r = sd_bus_process(bus, NULL);
		if (r < 0)
			return -1;
		if (r == 0)
			sd_bus_wait(bus, 50000);
	}
	return code;
}

static void fail(const char *what, int r) {
	fprintf(stderr, "screen-watch: %s: %s\n", what, strerror(r < 0 ? -r : r));
	exit(1);
}

/* the stream */
static struct pw_main_loop *loop;
static struct pw_stream *stream;
static struct spa_video_info_raw format;
static int frames;
static uint8_t pixel[4];
static uint32_t node;

static void on_param(void *data, uint32_t id, const struct spa_pod *param) {
	(void)data;
	if (param == NULL || id != SPA_PARAM_Format)
		return;
	spa_format_video_raw_parse(param, &format);
}

static void on_process(void *data) {
	(void)data;
	struct pw_buffer *b = pw_stream_dequeue_buffer(stream);
	if (b == NULL)
		return;
	struct spa_data *d = &b->buffer->datas[0];
	if (d->data != NULL && d->chunk->size > 0) {
		uint32_t stride = d->chunk->stride, w = format.size.width, h = format.size.height;
		uint8_t *at = (uint8_t *)d->data + d->chunk->offset + (h / 2) * stride + (w / 2) * 4;
		if ((h / 2) * stride + (w / 2) * 4 + 4 <= d->chunk->size)
			memcpy(pixel, at, 4);
		frames++;
	}
	pw_stream_queue_buffer(stream, b);
	if (frames >= 10)
		pw_main_loop_quit(loop);
}

static void on_state(void *data, enum pw_stream_state old, enum pw_stream_state state, const char *error) {
	(void)data;
	fprintf(stderr, "screen-watch: %s -> %s%s%s\n", pw_stream_state_as_string(old),
			pw_stream_state_as_string(state), error ? ": " : "", error ? error : "");
}

static const struct pw_stream_events events = {
	PW_VERSION_STREAM_EVENTS,
	.state_changed = on_state,
	.param_changed = on_param,
	.process = on_process,
};

static void on_timeout(void *data, uint64_t expirations) {
	(void)data; (void)expirations;
	pw_main_loop_quit(loop);
}

int main(int argc, char **argv) {
	uint32_t types = argc > 1 ? (uint32_t)atoi(argv[1]) : 1, cursor = argc > 2 ? (uint32_t)atoi(argv[2]) : 2;
	sd_bus_error e = SD_BUS_ERROR_NULL;
	sd_bus_message *reply = NULL;
	int r;

	if ((r = sd_bus_open_user(&bus)) < 0)
		fail("the bus", r);
	if ((r = sd_bus_match_signal(bus, NULL, NULL, NULL, "org.freedesktop.portal.Request", "Response", on_response, NULL)) < 0)
		fail("listening", r);

	r = sd_bus_call_method(bus, PORTAL, PATH, CAST, "CreateSession", &e, &reply, "a{sv}", 2,
			"handle_token", "s", "w1", "session_handle_token", "s", "watch");
	if (r < 0 || wait_for(reply) != 0)
		fail("CreateSession", r < 0 ? r : EIO);
	sd_bus_message_unref(reply);
	const char *session = NULL;
	/* a{sv}: session_handle s */
	sd_bus_message_enter_container(answer, 'a', "{sv}");
	while (sd_bus_message_enter_container(answer, 'e', "sv") > 0) {
		const char *key;
		sd_bus_message_read(answer, "s", &key);
		if (strcmp(key, "session_handle") == 0)
			sd_bus_message_read(answer, "v", "s", &session);
		else
			sd_bus_message_skip(answer, "v");
		sd_bus_message_exit_container(answer);
	}
	if (session == NULL)
		fail("no session", EIO);
	char *kept = strdup(session);

	r = sd_bus_call_method(bus, PORTAL, PATH, CAST, "SelectSources", &e, &reply, "oa{sv}", kept, 3,
			"handle_token", "s", "w2", "types", "u", types, "cursor_mode", "u", cursor);
	if (r < 0 || wait_for(reply) != 0)
		fail("SelectSources", r < 0 ? r : EIO);
	sd_bus_message_unref(reply);

	r = sd_bus_call_method(bus, PORTAL, PATH, CAST, "Start", &e, &reply, "osa{sv}", kept, "", 1,
			"handle_token", "s", "w3");
	if (r < 0 || wait_for(reply) != 0)
		fail("Start", r < 0 ? r : EIO);
	sd_bus_message_unref(reply);
	/* a{sv}: streams a(ua{sv}) */
	sd_bus_message_enter_container(answer, 'a', "{sv}");
	while (sd_bus_message_enter_container(answer, 'e', "sv") > 0) {
		const char *key;
		sd_bus_message_read(answer, "s", &key);
		if (strcmp(key, "streams") == 0) {
			sd_bus_message_enter_container(answer, 'v', "a(ua{sv})");
			sd_bus_message_enter_container(answer, 'a', "(ua{sv})");
			sd_bus_message_enter_container(answer, 'r', "ua{sv}");
			sd_bus_message_read(answer, "u", &node);
		} else {
			sd_bus_message_skip(answer, "v");
			sd_bus_message_exit_container(answer);
		}
		break;
	}
	if (node == 0)
		fail("no stream", EIO);

	r = sd_bus_call_method(bus, PORTAL, PATH, CAST, "OpenPipeWireRemote", &e, &reply, "oa{sv}", kept, 0);
	if (r < 0)
		fail("OpenPipeWireRemote", r);
	int fd;
	sd_bus_message_read(reply, "h", &fd);
	fd = dup(fd);

	pw_init(&argc, &argv);
	loop = pw_main_loop_new(NULL);
	struct pw_context *context = pw_context_new(pw_main_loop_get_loop(loop), NULL, 0);
	struct pw_core *core = pw_context_connect_fd(context, fd, NULL, 0);
	if (core == NULL)
		fail("PipeWire", errno);
	stream = pw_stream_new(core, "screen-watch", pw_properties_new(PW_KEY_MEDIA_TYPE, "Video",
			PW_KEY_MEDIA_CATEGORY, "Capture", PW_KEY_MEDIA_ROLE, "Screen", NULL));
	struct spa_hook listener;
	pw_stream_add_listener(stream, &listener, &events, NULL);

	uint8_t buffer[1024];
	struct spa_pod_builder b = SPA_POD_BUILDER_INIT(buffer, sizeof(buffer));
	const struct spa_pod *params[1];
	params[0] = spa_pod_builder_add_object(&b, SPA_TYPE_OBJECT_Format, SPA_PARAM_EnumFormat,
			SPA_FORMAT_mediaType, SPA_POD_Id(SPA_MEDIA_TYPE_video),
			SPA_FORMAT_mediaSubtype, SPA_POD_Id(SPA_MEDIA_SUBTYPE_raw),
			SPA_FORMAT_VIDEO_format, SPA_POD_CHOICE_ENUM_Id(5, SPA_VIDEO_FORMAT_BGRx,
				SPA_VIDEO_FORMAT_BGRx, SPA_VIDEO_FORMAT_RGBx, SPA_VIDEO_FORMAT_BGRA, SPA_VIDEO_FORMAT_RGBA),
			SPA_FORMAT_VIDEO_size, SPA_POD_CHOICE_RANGE_Rectangle(&SPA_RECTANGLE(1920, 1080),
				&SPA_RECTANGLE(1, 1), &SPA_RECTANGLE(8192, 8192)),
			SPA_FORMAT_VIDEO_framerate, SPA_POD_CHOICE_RANGE_Fraction(&SPA_FRACTION(30, 1),
				&SPA_FRACTION(0, 1), &SPA_FRACTION(1000, 1)));
	if ((r = pw_stream_connect(stream, PW_DIRECTION_INPUT, node,
			PW_STREAM_FLAG_AUTOCONNECT | PW_STREAM_FLAG_MAP_BUFFERS, params, 1)) < 0)
		fail("connecting", r);

	struct spa_source *timer = pw_loop_add_timer(pw_main_loop_get_loop(loop), on_timeout, NULL);
	struct timespec twenty = {20, 0};
	pw_loop_update_timer(pw_main_loop_get_loop(loop), timer, &twenty, NULL, false);
	pw_main_loop_run(loop);

	printf("node %u format %u size %ux%u frames %d pixel %u,%u,%u\n", node, format.format,
			format.size.width, format.size.height, frames, pixel[0], pixel[1], pixel[2]);
	fflush(stdout);
	return frames >= 10 ? 0 : 1;
}
