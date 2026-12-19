/*
 * qwertywm-pointer-focus — transparent layer-shell surfaces on every output
 * used to focus an output when the pointer enters an empty monitor.
 *
 * Native Wayland client (libwayland-client + wlr-layer-shell-unstable-v1),
 * no GTK/cairo/Python. On pointer enter or BTN_LEFT press over a surface it
 * sends {"op":"pointer-focus","name":"<output>"} to the qwertywm-helper
 * daemon socket (which applies focus-follows-cursor and focus-output).
 */

#define _GNU_SOURCE

#include <errno.h>
#include <fcntl.h>
#include <limits.h>
#include <poll.h>
#include <signal.h>
#include <stdarg.h>
#include <stdbool.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/mman.h>
#include <sys/socket.h>
#include <sys/stat.h>
#include <sys/syscall.h>
#include <sys/types.h>
#include <sys/un.h>
#include <time.h>
#include <unistd.h>

#include <wayland-client.h>
#include "wlr-layer-shell-unstable-v1-client-protocol.h"

#ifndef BTN_LEFT
#define BTN_LEFT 0x110
#endif
#ifndef MFD_CLOEXEC
#define MFD_CLOEXEC 0x0001U
#endif

#define NAMESPACE "qwertywm-pointer-focus"
#define GRACE_MS 600
#define RATE_LIMIT_MS 150
#define SOCKET_TIMEOUT_MS 50
#define LOG_MAX_BYTES (256 * 1024)

/*
 * The generated wlr-layer-shell protocol table references
 * xdg_popup_interface for the get_popup request we never use. Provide a
 * placeholder so the binary links with only wayland-client (no xdg-shell
 * generated code needed).
 */
const struct wl_interface xdg_popup_interface = {
	"xdg_popup", 1, 0, NULL, 0, NULL,
};

typedef struct Buffer Buffer;
typedef struct OutputRec OutputRec;

struct Buffer {
	struct wl_buffer *wl_buffer;
	void *data;
	size_t size;
	uint32_t width;
	uint32_t height;
	int in_use;
	int stale;
	Buffer *prev;
	Buffer *next;
};

struct OutputRec {
	struct wl_output *wl_output;
	uint32_t global_name;
	uint32_t version;
	char name[128];
	int has_name;
	int created;
	int closed;
	struct wl_surface *surface;
	struct zwlr_layer_surface_v1 *layer_surface;
	Buffer *buffer;
	OutputRec *next;
};

static struct wl_display *display;
static struct wl_registry *registry;
static struct wl_compositor *compositor;
static struct wl_shm *shm;
static struct wl_seat *seat;
static struct wl_pointer *pointer;
static struct zwlr_layer_shell_v1 *layer_shell;

static OutputRec *outputs_head;
static Buffer *buffers_head;
static unsigned int output_fallback_index = 1;

static volatile sig_atomic_t running = 1;
static int64_t grace_until_ms;
static int64_t last_call_ms;
static int64_t last_error_log_ms;
static struct wl_surface *pointer_surface;

static int64_t now_ms(void)
{
	struct timespec ts;
	clock_gettime(CLOCK_MONOTONIC, &ts);
	return (int64_t)ts.tv_sec * 1000 + (int64_t)ts.tv_nsec / 1000000;
}

/* ------------------------------------------------------------------------- */
/* Logging (rate-limited, rotates at 256 KiB)                                */
/* ------------------------------------------------------------------------- */

static void log_msg(const char *fmt, ...)
{
	const char *home = getenv("HOME");
	if (!home || !*home)
		return;

	char cache_dir[PATH_MAX];
	char path[PATH_MAX];
	char rotated[PATH_MAX];
	if (snprintf(cache_dir, sizeof(cache_dir), "%s/.cache", home) >= (int)sizeof(cache_dir))
		return;
	(void)mkdir(cache_dir, 0700);
	if (snprintf(cache_dir, sizeof(cache_dir), "%s/.cache/qwertywm", home) >= (int)sizeof(cache_dir))
		return;
	(void)mkdir(cache_dir, 0700);
	if (snprintf(path, sizeof(path), "%s/pointer-focus.log", cache_dir) >= (int)sizeof(path))
		return;

	struct stat st;
	if (stat(path, &st) == 0 && st.st_size > LOG_MAX_BYTES) {
		if (snprintf(rotated, sizeof(rotated), "%s.1", path) < (int)sizeof(rotated))
			(void)rename(path, rotated);
	}

	char ts[32];
	time_t now = time(NULL);
	struct tm tm;
	localtime_r(&now, &tm);
	strftime(ts, sizeof(ts), "%Y-%m-%d %H:%M:%S", &tm);

	char msg[1024];
	va_list ap;
	va_start(ap, fmt);
	vsnprintf(msg, sizeof(msg), fmt, ap);
	va_end(ap);

	char line[1200];
	int n = snprintf(line, sizeof(line), "%s %s\n", ts, msg);
	if (n <= 0 || n >= (int)sizeof(line))
		return;
	int fd = open(path, O_WRONLY | O_CREAT | O_APPEND | O_CLOEXEC, 0600);
	if (fd < 0)
		return;
	size_t off = 0;
	while (off < (size_t)n) {
		ssize_t w = write(fd, line + off, (size_t)n - off);
		if (w < 0) {
			if (errno == EINTR)
				continue;
			break;
		}
		off += (size_t)w;
	}
	close(fd);
}

static void log_error_throttled(const char *fmt, ...)
{
	int64_t now = now_ms();
	if (last_error_log_ms != 0 && now - last_error_log_ms < 60000)
		return;
	last_error_log_ms = now;
	char msg[900];
	va_list ap;
	va_start(ap, fmt);
	vsnprintf(msg, sizeof(msg), fmt, ap);
	va_end(ap);
	log_msg("%s", msg);
}

/* ------------------------------------------------------------------------- */
/* Helper daemon socket                                                      */
/* ------------------------------------------------------------------------- */

static void json_escape(const char *in, char *out, size_t outsz)
{
	size_t o = 0;
	if (outsz == 0)
		return;
	for (const unsigned char *p = (const unsigned char *)in; *p; p++) {
		unsigned char c = *p;
		if (o + 8 >= outsz)
			break;
		switch (c) {
		case '"':
		case '\\':
			out[o++] = '\\';
			out[o++] = (char)c;
			break;
		case '\n':
			out[o++] = '\\';
			out[o++] = 'n';
			break;
		case '\r':
			out[o++] = '\\';
			out[o++] = 'r';
			break;
		case '\t':
			out[o++] = '\\';
			out[o++] = 't';
			break;
		default:
			if (c < 0x20) {
				int n = snprintf(out + o, outsz - o, "\\u%04x", c);
				if (n > 0)
					o += (size_t)n;
			} else {
				out[o++] = (char)c;
			}
			break;
		}
	}
	out[o] = '\0';
}

static int helper_socket_path(char *buf, size_t len)
{
	const char *env = getenv("QWERTYWM_HELPER_SOCK");
	if (env && *env)
		return snprintf(buf, len, "%s", env) >= (int)len ? -1 : 0;
	const char *dir = getenv("XDG_RUNTIME_DIR");
	if (!dir || !*dir)
		dir = "/tmp";
	return snprintf(buf, len, "%s/qwertywm-helper.sock", dir) >= (int)len ? -1 : 0;
}

static int send_all_deadline(int fd, const char *buf, size_t len, int64_t deadline)
{
	size_t off = 0;
	while (off < len) {
		ssize_t n = send(fd, buf + off, len - off, MSG_NOSIGNAL);
		if (n > 0) {
			off += (size_t)n;
			continue;
		}
		if (n < 0 && errno == EINTR)
			continue;
		if (n < 0 && (errno == EAGAIN || errno == EWOULDBLOCK)) {
			int64_t rem = deadline - now_ms();
			if (rem <= 0)
				return -1;
			struct pollfd pfd = { .fd = fd, .events = POLLOUT };
			int pr = poll(&pfd, 1, (int)rem);
			if (pr < 0) {
				if (errno == EINTR)
					continue;
				return -1;
			}
			if (pr == 0)
				return -1;
			continue;
		}
		return -1;
	}
	return 0;
}

static int send_helper_command(const char *msg, size_t len)
{
	char path[sizeof(((struct sockaddr_un *)0)->sun_path)];
	if (helper_socket_path(path, sizeof(path)) != 0)
		return -1;
	struct sockaddr_un addr;
	memset(&addr, 0, sizeof(addr));
	addr.sun_family = AF_UNIX;
	if (strlen(path) >= sizeof(addr.sun_path))
		return -1;
	strcpy(addr.sun_path, path);

	int fd = socket(AF_UNIX, SOCK_STREAM | SOCK_NONBLOCK | SOCK_CLOEXEC, 0);
	if (fd < 0)
		return -1;
	int64_t deadline = now_ms() + SOCKET_TIMEOUT_MS;
	int r = connect(fd, (struct sockaddr *)&addr, sizeof(addr));
	if (r < 0 && (errno == EINPROGRESS || errno == EAGAIN)) {
		for (;;) {
			int64_t rem = deadline - now_ms();
			if (rem <= 0) {
				close(fd);
				return -1;
			}
			struct pollfd pfd = { .fd = fd, .events = POLLOUT };
			int pr = poll(&pfd, 1, (int)rem);
			if (pr < 0) {
				if (errno == EINTR)
					continue;
				close(fd);
				return -1;
			}
			if (pr == 0) {
				close(fd);
				return -1;
			}
			int err = 0;
			socklen_t elen = sizeof(err);
			if (getsockopt(fd, SOL_SOCKET, SO_ERROR, &err, &elen) < 0 || err != 0) {
				close(fd);
				return -1;
			}
			break;
		}
	} else if (r < 0) {
		close(fd);
		return -1;
	}

	int ok = send_all_deadline(fd, msg, len, deadline);
	close(fd);
	return ok;
}

static void trigger_focus(const char *name, const char *reason)
{
	if (!name || !*name)
		return;
	int64_t now = now_ms();
	if (now < grace_until_ms)
		return;
	if (last_call_ms != 0 && now - last_call_ms < RATE_LIMIT_MS)
		return;
	last_call_ms = now;

	char escaped[1024];
	json_escape(name, escaped, sizeof(escaped));
	char msg[1200];
	int n = snprintf(msg, sizeof(msg), "{\"op\":\"pointer-focus\",\"name\":\"%s\"}\n", escaped);
	if (n <= 0 || n >= (int)sizeof(msg))
		return;
	if (send_helper_command(msg, (size_t)n) != 0)
		log_error_throttled("pointer-focus %s (%s): fallo socket helper", name, reason);
}

/* ------------------------------------------------------------------------- */
/* SHM buffers                                                               */
/* ------------------------------------------------------------------------- */

static int create_shm_fd(size_t size)
{
	int fd = -1;
#ifdef SYS_memfd_create
	fd = (int)syscall(SYS_memfd_create, "qwertywm-pointer-focus", MFD_CLOEXEC);
	if (fd >= 0) {
		if (ftruncate(fd, (off_t)size) == 0)
			return fd;
		close(fd);
		fd = -1;
	}
#endif
	const char *dir = getenv("XDG_RUNTIME_DIR");
	if (!dir || !*dir)
		dir = "/tmp";
	char path[PATH_MAX];
	if (snprintf(path, sizeof(path), "%s/qwertywm-pf-XXXXXX", dir) >= (int)sizeof(path))
		return -1;
	fd = mkstemp(path);
	if (fd < 0)
		return -1;
	unlink(path);
	if (ftruncate(fd, (off_t)size) != 0) {
		close(fd);
		return -1;
	}
	return fd;
}

static void free_buffer(Buffer *b)
{
	if (!b)
		return;
	if (b->prev)
		b->prev->next = b->next;
	else if (buffers_head == b)
		buffers_head = b->next;
	if (b->next)
		b->next->prev = b->prev;
	if (b->wl_buffer)
		wl_buffer_destroy(b->wl_buffer);
	if (b->data && b->data != MAP_FAILED)
		munmap(b->data, b->size);
	free(b);
}

static void buffer_handle_release(void *data, struct wl_buffer *wl_buffer)
{
	(void)wl_buffer;
	Buffer *b = data;
	b->in_use = 0;
	if (b->stale)
		free_buffer(b);
}

static const struct wl_buffer_listener buffer_listener = {
	.release = buffer_handle_release,
};

static Buffer *create_buffer(uint32_t width, uint32_t height)
{
	if (!shm)
		return NULL;
	size_t size = (size_t)width * (size_t)height * 4u;
	if (size == 0)
		return NULL;
	int fd = create_shm_fd(size);
	if (fd < 0)
		return NULL;
	void *data = mmap(NULL, size, PROT_READ | PROT_WRITE, MAP_SHARED, fd, 0);
	if (data == MAP_FAILED) {
		close(fd);
		return NULL;
	}
	/* ftruncate zero-fills the memfd/tmpfile sparsely; not touching the
	 * full-screen pages keeps the client RSS around ~3 MB while the buffer
	 * content is still all zero (transparent ARGB8888). */
	struct wl_shm_pool *pool = wl_shm_create_pool(shm, fd, (int32_t)size);
	if (!pool) {
		munmap(data, size);
		close(fd);
		return NULL;
	}
	struct wl_buffer *wl_buffer = wl_shm_pool_create_buffer(pool, 0,
		(int32_t)width, (int32_t)height, (int32_t)(width * 4u), WL_SHM_FORMAT_ARGB8888);
	wl_shm_pool_destroy(pool);
	close(fd);
	if (!wl_buffer) {
		munmap(data, size);
		return NULL;
	}
	Buffer *b = calloc(1, sizeof(*b));
	if (!b) {
		wl_buffer_destroy(wl_buffer);
		munmap(data, size);
		return NULL;
	}
	b->wl_buffer = wl_buffer;
	b->data = data;
	b->size = size;
	b->width = width;
	b->height = height;
	b->next = buffers_head;
	if (buffers_head)
		buffers_head->prev = b;
	buffers_head = b;
	wl_buffer_add_listener(wl_buffer, &buffer_listener, b);
	return b;
}

/* ------------------------------------------------------------------------- */
/* Outputs and layer surfaces                                                */
/* ------------------------------------------------------------------------- */

static OutputRec *find_output_by_surface(struct wl_surface *surface)
{
	if (!surface)
		return NULL;
	for (OutputRec *rec = outputs_head; rec; rec = rec->next) {
		if (rec->surface == surface)
			return rec;
	}
	return NULL;
}

static void destroy_layer_resources(OutputRec *rec)
{
	if (!rec)
		return;
	if (rec->layer_surface) {
		uint32_t v = wl_proxy_get_version((struct wl_proxy *)rec->layer_surface);
		if (v >= 3)
			zwlr_layer_surface_v1_destroy(rec->layer_surface);
		else
			wl_proxy_destroy((struct wl_proxy *)rec->layer_surface);
		rec->layer_surface = NULL;
	}
	if (rec->surface) {
		wl_surface_destroy(rec->surface);
		rec->surface = NULL;
	}
	if (rec->buffer) {
		free_buffer(rec->buffer);
		rec->buffer = NULL;
	}
}

static void output_destroy(OutputRec *rec)
{
	if (!rec)
		return;
	destroy_layer_resources(rec);
	if (rec->wl_output) {
		uint32_t v = wl_proxy_get_version((struct wl_proxy *)rec->wl_output);
		if (v >= 3)
			wl_output_release(rec->wl_output);
		else
			wl_output_destroy(rec->wl_output);
		rec->wl_output = NULL;
	}
	free(rec);
}

static void layer_surface_handle_configure(void *data,
	struct zwlr_layer_surface_v1 *layer_surface,
	uint32_t serial, uint32_t width, uint32_t height)
{
	OutputRec *rec = data;
	if (!rec || !rec->surface || !shm)
		return;
	zwlr_layer_surface_v1_ack_configure(layer_surface, serial);
	if (width == 0 || height == 0) {
		width = 1;
		height = 1;
	}

	Buffer *buf = rec->buffer;
	if (buf && (buf->width != width || buf->height != height)) {
		if (buf->in_use) {
			buf->stale = 1;
			rec->buffer = NULL;
			buf = NULL;
		} else {
			free_buffer(buf);
			rec->buffer = NULL;
			buf = NULL;
		}
	}
	if (buf && buf->in_use) {
		buf->stale = 1;
		rec->buffer = NULL;
		buf = NULL;
	}
	if (!buf) {
		buf = create_buffer(width, height);
		if (!buf) {
			log_error_throttled("no pude crear buffer %ux%u para %s", width, height, rec->name);
			return;
		}
		rec->buffer = buf;
	}
	wl_surface_attach(rec->surface, buf->wl_buffer, 0, 0);
	wl_surface_damage(rec->surface, 0, 0, (int32_t)width, (int32_t)height);
	wl_surface_commit(rec->surface);
	buf->in_use = 1;
	buf->stale = 0;
}

static void layer_surface_handle_closed(void *data,
	struct zwlr_layer_surface_v1 *layer_surface)
{
	(void)layer_surface;
	OutputRec *rec = data;
	if (!rec)
		return;
	destroy_layer_resources(rec);
	rec->closed = 1;
}

static const struct zwlr_layer_surface_v1_listener layer_surface_listener = {
	.configure = layer_surface_handle_configure,
	.closed = layer_surface_handle_closed,
};

static void create_layer_surface(OutputRec *rec)
{
	if (!rec || rec->created || rec->closed || !rec->has_name)
		return;
	if (!compositor || !layer_shell || !rec->wl_output)
		return;
	struct wl_surface *surface = wl_compositor_create_surface(compositor);
	if (!surface) {
		log_error_throttled("no pude crear wl_surface para %s", rec->name);
		return;
	}
	struct zwlr_layer_surface_v1 *ls = zwlr_layer_shell_v1_get_layer_surface(
		layer_shell, surface, rec->wl_output,
		ZWLR_LAYER_SHELL_V1_LAYER_BOTTOM, NAMESPACE);
	if (!ls) {
		wl_surface_destroy(surface);
		log_error_throttled("no pude crear layer_surface para %s", rec->name);
		return;
	}
	rec->surface = surface;
	rec->layer_surface = ls;
	zwlr_layer_surface_v1_add_listener(ls, &layer_surface_listener, rec);
	zwlr_layer_surface_v1_set_size(ls, 0, 0);
	zwlr_layer_surface_v1_set_anchor(ls,
		ZWLR_LAYER_SURFACE_V1_ANCHOR_TOP |
		ZWLR_LAYER_SURFACE_V1_ANCHOR_BOTTOM |
		ZWLR_LAYER_SURFACE_V1_ANCHOR_LEFT |
		ZWLR_LAYER_SURFACE_V1_ANCHOR_RIGHT);
	zwlr_layer_surface_v1_set_exclusive_zone(ls, 0);
	zwlr_layer_surface_v1_set_keyboard_interactivity(ls,
		ZWLR_LAYER_SURFACE_V1_KEYBOARD_INTERACTIVITY_NONE);
	/* The output is selected via get_layer_surface(output); layer-shell v4
	 * has no separate set_output request. */
	wl_surface_commit(surface);
	rec->created = 1;
}

static int output_names_list(char *buf, size_t bufsz, int *count_out)
{
	size_t off = 0;
	int count = 0;
	buf[0] = '\0';
	for (OutputRec *rec = outputs_head; rec; rec = rec->next) {
		if (!rec->created || !rec->has_name)
			continue;
		if (off > 0 && off + 2 < bufsz) {
			buf[off++] = ',';
			buf[off++] = ' ';
		}
		int n = snprintf(buf + off, bufsz - off, "%s", rec->name);
		if (n > 0 && off + (size_t)n < bufsz)
			off += (size_t)n;
		count++;
	}
	if (count_out)
		*count_out = count;
	return count;
}

static void sync_pending_surfaces(bool initial)
{
	int created = 0;
	if (compositor && layer_shell) {
		for (OutputRec *rec = outputs_head; rec; rec = rec->next) {
			if (!rec->created && !rec->closed && rec->has_name) {
				create_layer_surface(rec);
				if (rec->created)
					created++;
			}
		}
	}
	if (created > 0) {
		grace_until_ms = now_ms() + GRACE_MS;
		char names[512];
		int count = 0;
		output_names_list(names, sizeof(names), &count);
		if (initial)
			log_msg("listo: %d monitores -> [%s]", count, names);
		else
			log_msg("hotplug: %d monitores -> [%s]", count, names);
		if (display)
			wl_display_flush(display);
	} else if (initial) {
		log_msg("sin monitores todavía");
	}
}

/* ------------------------------------------------------------------------- */
/* Registry                                                                  */
/* ------------------------------------------------------------------------- */

static void output_handle_geometry(void *data, struct wl_output *wl_output,
	int32_t x, int32_t y, int32_t physical_width, int32_t physical_height,
	int32_t subpixel, const char *make, const char *model, int32_t transform)
{
	(void)data; (void)wl_output; (void)x; (void)y;
	(void)physical_width; (void)physical_height; (void)subpixel;
	(void)make; (void)model; (void)transform;
}

static void output_handle_mode(void *data, struct wl_output *wl_output,
	uint32_t flags, int32_t width, int32_t height, int32_t refresh)
{
	(void)data; (void)wl_output; (void)flags;
	(void)width; (void)height; (void)refresh;
}

static void output_handle_done(void *data, struct wl_output *wl_output)
{
	(void)data; (void)wl_output;
}

static void output_handle_scale(void *data, struct wl_output *wl_output, int32_t factor)
{
	(void)data; (void)wl_output; (void)factor;
}

static void output_handle_name(void *data, struct wl_output *wl_output, const char *name)
{
	(void)wl_output;
	OutputRec *rec = data;
	if (!rec || !name || !*name)
		return;
	int had_name = rec->has_name;
	snprintf(rec->name, sizeof(rec->name), "%s", name);
	rec->has_name = 1;
	if (!had_name)
		log_msg("output detectado: %s", rec->name);
}

static void output_handle_description(void *data, struct wl_output *wl_output, const char *description)
{
	(void)data; (void)wl_output; (void)description;
}

static const struct wl_output_listener output_listener = {
	.geometry = output_handle_geometry,
	.mode = output_handle_mode,
	.done = output_handle_done,
	.scale = output_handle_scale,
	.name = output_handle_name,
	.description = output_handle_description,
};

/* ------------------------------------------------------------------------- */
/* Seat and pointer                                                          */
/* ------------------------------------------------------------------------- */

static void pointer_handle_enter(void *data, struct wl_pointer *wl_pointer,
	uint32_t serial, struct wl_surface *surface,
	wl_fixed_t surface_x, wl_fixed_t surface_y)
{
	(void)data; (void)wl_pointer; (void)serial;
	(void)surface_x; (void)surface_y;
	pointer_surface = surface;
	OutputRec *rec = find_output_by_surface(surface);
	if (rec && rec->has_name)
		trigger_focus(rec->name, "enter");
}

static void pointer_handle_leave(void *data, struct wl_pointer *wl_pointer,
	uint32_t serial, struct wl_surface *surface)
{
	(void)data; (void)wl_pointer; (void)serial;
	if (pointer_surface == surface)
		pointer_surface = NULL;
}

static void pointer_handle_motion(void *data, struct wl_pointer *wl_pointer,
	uint32_t time, wl_fixed_t surface_x, wl_fixed_t surface_y)
{
	(void)data; (void)wl_pointer; (void)time; (void)surface_x; (void)surface_y;
}

static void pointer_handle_button(void *data, struct wl_pointer *wl_pointer,
	uint32_t serial, uint32_t time, uint32_t button, uint32_t state)
{
	(void)data; (void)wl_pointer; (void)serial; (void)time;
	if (button != BTN_LEFT || state != WL_POINTER_BUTTON_STATE_PRESSED)
		return;
	/* Button events don't carry the surface; use the layer surface from the
	 * last pointer enter while the pointer is over it. */
	OutputRec *rec = find_output_by_surface(pointer_surface);
	if (rec && rec->has_name)
		trigger_focus(rec->name, "button");
}

static void pointer_handle_axis(void *data, struct wl_pointer *wl_pointer,
	uint32_t time, uint32_t axis, wl_fixed_t value)
{
	(void)data; (void)wl_pointer; (void)time; (void)axis; (void)value;
}

static void pointer_handle_frame(void *data, struct wl_pointer *wl_pointer)
{
	(void)data; (void)wl_pointer;
}

static void pointer_handle_axis_source(void *data, struct wl_pointer *wl_pointer,
	uint32_t axis_source)
{
	(void)data; (void)wl_pointer; (void)axis_source;
}

static void pointer_handle_axis_stop(void *data, struct wl_pointer *wl_pointer,
	uint32_t time, uint32_t axis)
{
	(void)data; (void)wl_pointer; (void)time; (void)axis;
}

static void pointer_handle_axis_discrete(void *data, struct wl_pointer *wl_pointer,
	uint32_t axis, int32_t discrete)
{
	(void)data; (void)wl_pointer; (void)axis; (void)discrete;
}

static void pointer_handle_axis_value120(void *data, struct wl_pointer *wl_pointer,
	uint32_t axis, int32_t value120)
{
	(void)data; (void)wl_pointer; (void)axis; (void)value120;
}

static void pointer_handle_axis_relative_direction(void *data,
	struct wl_pointer *wl_pointer, uint32_t axis, uint32_t direction)
{
	(void)data; (void)wl_pointer; (void)axis; (void)direction;
}

static void pointer_handle_warp(void *data, struct wl_pointer *wl_pointer,
	wl_fixed_t surface_x, wl_fixed_t surface_y)
{
	(void)data; (void)wl_pointer; (void)surface_x; (void)surface_y;
}

static const struct wl_pointer_listener pointer_listener = {
	.enter = pointer_handle_enter,
	.leave = pointer_handle_leave,
	.motion = pointer_handle_motion,
	.button = pointer_handle_button,
	.axis = pointer_handle_axis,
	.frame = pointer_handle_frame,
	.axis_source = pointer_handle_axis_source,
	.axis_stop = pointer_handle_axis_stop,
	.axis_discrete = pointer_handle_axis_discrete,
	.axis_value120 = pointer_handle_axis_value120,
	.axis_relative_direction = pointer_handle_axis_relative_direction,
	.warp = pointer_handle_warp,
};

static void release_pointer(void)
{
	if (!pointer)
		return;
	uint32_t v = wl_proxy_get_version((struct wl_proxy *)pointer);
	if (v >= 3)
		wl_pointer_release(pointer);
	else
		wl_pointer_destroy(pointer);
	pointer = NULL;
}

static void seat_handle_capabilities(void *data, struct wl_seat *wl_seat,
	uint32_t capabilities)
{
	(void)data;
	if ((capabilities & WL_SEAT_CAPABILITY_POINTER) && !pointer) {
		pointer = wl_seat_get_pointer(wl_seat);
		if (pointer)
			wl_pointer_add_listener(pointer, &pointer_listener, NULL);
	} else if (!(capabilities & WL_SEAT_CAPABILITY_POINTER) && pointer) {
		release_pointer();
	}
}

static void seat_handle_name(void *data, struct wl_seat *wl_seat, const char *name)
{
	(void)data; (void)wl_seat; (void)name;
}

static const struct wl_seat_listener seat_listener = {
	.capabilities = seat_handle_capabilities,
	.name = seat_handle_name,
};

/* ------------------------------------------------------------------------- */
/* Registry callbacks                                                        */
/* ------------------------------------------------------------------------- */

static uint32_t min_version(uint32_t a, uint32_t b)
{
	return a < b ? a : b;
}

static void registry_handle_global(void *data, struct wl_registry *registry_handle,
	uint32_t name, const char *interface, uint32_t version)
{
	(void)data;
	if (strcmp(interface, wl_compositor_interface.name) == 0 && !compositor) {
		uint32_t v = min_version(version, 4);
		compositor = wl_registry_bind(registry_handle, name, &wl_compositor_interface, v);
	} else if (strcmp(interface, wl_shm_interface.name) == 0 && !shm) {
		shm = wl_registry_bind(registry_handle, name, &wl_shm_interface, 1);
	} else if (strcmp(interface, wl_seat_interface.name) == 0 && !seat) {
		uint32_t v = min_version(version, 7);
		seat = wl_registry_bind(registry_handle, name, &wl_seat_interface, v);
		if (seat)
			wl_seat_add_listener(seat, &seat_listener, NULL);
	} else if (strcmp(interface, zwlr_layer_shell_v1_interface.name) == 0 && !layer_shell) {
		uint32_t v = min_version(version, 4);
		layer_shell = wl_registry_bind(registry_handle, name, &zwlr_layer_shell_v1_interface, v);
	} else if (strcmp(interface, wl_output_interface.name) == 0) {
		OutputRec *rec = calloc(1, sizeof(*rec));
		if (!rec)
			return;
		uint32_t v = min_version(version, 4);
		rec->global_name = name;
		rec->version = v;
		rec->wl_output = wl_registry_bind(registry_handle, name, &wl_output_interface, v);
		if (!rec->wl_output) {
			free(rec);
			return;
		}
		wl_output_add_listener(rec->wl_output, &output_listener, rec);
		rec->next = outputs_head;
		outputs_head = rec;
		if (v < 4) {
			rec->has_name = 1;
			snprintf(rec->name, sizeof(rec->name), "output-%u", output_fallback_index++);
			log_msg("output detectado: %s (fallback sin wl_output.name)", rec->name);
		}
	}
}

static void registry_handle_global_remove(void *data, struct wl_registry *registry_handle,
	uint32_t name)
{
	(void)data; (void)registry_handle;
	OutputRec **link = &outputs_head;
	while (*link) {
		OutputRec *rec = *link;
		if (rec->global_name == name) {
			*link = rec->next;
			char removed[128];
			snprintf(removed, sizeof(removed), "%s", rec->name[0] ? rec->name : "?");
			if (rec->surface && rec->surface == pointer_surface)
				pointer_surface = NULL;
			output_destroy(rec);
			log_msg("hotplug: output eliminado: %s", removed);
			return;
		}
		link = &rec->next;
	}
}

static const struct wl_registry_listener registry_listener = {
	.global = registry_handle_global,
	.global_remove = registry_handle_global_remove,
};

/* ------------------------------------------------------------------------- */
/* Signals and cleanup                                                       */
/* ------------------------------------------------------------------------- */

static void handle_signal(int sig)
{
	(void)sig;
	running = 0;
}

static void setup_signals(void)
{
	struct sigaction sa;
	memset(&sa, 0, sizeof(sa));
	sa.sa_handler = handle_signal;
	sigemptyset(&sa.sa_mask);
	sa.sa_flags = 0;
	sigaction(SIGINT, &sa, NULL);
	sigaction(SIGTERM, &sa, NULL);
	signal(SIGPIPE, SIG_IGN);
}

static void cleanup_all(void)
{
	OutputRec *rec = outputs_head;
	while (rec) {
		OutputRec *next = rec->next;
		output_destroy(rec);
		rec = next;
	}
	outputs_head = NULL;
	while (buffers_head)
		free_buffer(buffers_head);

	release_pointer();
	if (seat) {
		uint32_t v = wl_proxy_get_version((struct wl_proxy *)seat);
		if (v >= 5)
			wl_seat_release(seat);
		else
			wl_seat_destroy(seat);
		seat = NULL;
	}
	if (layer_shell) {
		uint32_t v = wl_proxy_get_version((struct wl_proxy *)layer_shell);
		if (v >= 3)
			zwlr_layer_shell_v1_destroy(layer_shell);
		else
			wl_proxy_destroy((struct wl_proxy *)layer_shell);
		layer_shell = NULL;
	}
	if (shm) {
		wl_shm_destroy(shm);
		shm = NULL;
	}
	if (compositor) {
		wl_compositor_destroy(compositor);
		compositor = NULL;
	}
	if (registry) {
		wl_registry_destroy(registry);
		registry = NULL;
	}
	if (display) {
		wl_display_flush(display);
		wl_display_disconnect(display);
		display = NULL;
	}
}

/* ------------------------------------------------------------------------- */
/* Main loop                                                                 */
/* ------------------------------------------------------------------------- */

static int dispatch_loop(void)
{
	while (running) {
		while (wl_display_prepare_read(display) != 0) {
			if (wl_display_dispatch_pending(display) < 0)
				return -1;
			if (!running)
				return 0;
		}
		if (wl_display_flush(display) < 0 && errno != EAGAIN) {
			wl_display_cancel_read(display);
			return -1;
		}
		struct pollfd pfd = { .fd = wl_display_get_fd(display), .events = POLLIN };
		int ret = poll(&pfd, 1, 200);
		if (ret > 0 && (pfd.revents & POLLIN)) {
			if (wl_display_read_events(display) < 0)
				return -1;
			if (wl_display_dispatch_pending(display) < 0)
				return -1;
		} else {
			wl_display_cancel_read(display);
			if (ret < 0 && errno != EINTR)
				return -1;
			if (ret > 0 && (pfd.revents & (POLLERR | POLLHUP | POLLNVAL)))
				return -1;
		}
		sync_pending_surfaces(false);
	}
	return 0;
}

int main(void)
{
	running = 1;
	setup_signals();

	display = wl_display_connect(NULL);
	if (!display)
		return 0;

	grace_until_ms = now_ms() + GRACE_MS;
	log_msg("arranque");

	registry = wl_display_get_registry(display);
	if (!registry) {
		log_error_throttled("no pude obtener wl_registry");
		cleanup_all();
		return 0;
	}
	wl_registry_add_listener(registry, &registry_listener, NULL);

	if (wl_display_roundtrip(display) < 0) {
		log_error_throttled("roundtrip inicial falló");
		cleanup_all();
		return 0;
	}
	if (wl_display_roundtrip(display) < 0) {
		log_error_throttled("roundtrip de outputs falló");
		cleanup_all();
		return 0;
	}
	sync_pending_surfaces(true);

	if (!running) {
		cleanup_all();
		log_msg("salida limpia");
		return 0;
	}

	int loop_rc = dispatch_loop();

	cleanup_all();
	if (loop_rc < 0)
		log_error_throttled("loop Wayland terminó con error");
	log_msg("salida limpia");
	return 0;
}
