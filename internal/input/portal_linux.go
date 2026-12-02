//go:build linux && cgo

package input

/*
#cgo pkg-config: gio-2.0
#include <gio/gio.h>
#include <stdint.h>
#include <stdlib.h>
#include <string.h>

extern void inputGoPortalActivated(uintptr_t handle, char *shortcut_id);

typedef struct {
    uintptr_t handle;
    GDBusConnection *bus;
    GMainLoop *loop;
    GMainContext *ctx;
    char *session_handle;
    guint sub_id;
} PortalState;

static char *portal_call_create_session(GDBusConnection *bus, const char *token) {
    GVariantBuilder opts;
    g_variant_builder_init(&opts, G_VARIANT_TYPE_VARDICT);
    g_variant_builder_add(&opts, "{sv}", "handle_token", g_variant_new_string(token));
    g_variant_builder_add(&opts, "{sv}", "session_handle_token", g_variant_new_string(token));
    GError *err = NULL;
    GVariant *res = g_dbus_connection_call_sync(
        bus,
        "org.freedesktop.portal.Desktop",
        "/org/freedesktop/portal/desktop",
        "org.freedesktop.portal.GlobalShortcuts",
        "CreateSession",
        g_variant_new("(a{sv})", &opts),
        G_VARIANT_TYPE("(o)"),
        G_DBUS_CALL_FLAGS_NONE,
        3000,
        NULL,
        &err
    );
    if (err != NULL || res == NULL) {
        if (err) g_error_free(err);
        return NULL;
    }
    const char *req_path = NULL;
    g_variant_get(res, "(&o)", &req_path);
    char *out = req_path ? g_strdup(req_path) : NULL;
    g_variant_unref(res);
    return out;
}

static void on_portal_activated(GDBusConnection *conn, const gchar *sender,
    const gchar *obj_path, const gchar *iface, const gchar *sig,
    GVariant *params, gpointer user_data) {
    (void)conn; (void)sender; (void)obj_path; (void)iface; (void)sig;
    PortalState *st = (PortalState *)user_data;
    const char *session = NULL;
    const char *shortcut_id = NULL;
    guint64 ts = 0;
    GVariantIter *opts = NULL;
    g_variant_get(params, "(&o&sta{sv})", &session, &shortcut_id, &ts, &opts);
    if (opts) g_variant_iter_free(opts);
    if (shortcut_id && st->session_handle && g_strcmp0(session, st->session_handle) == 0) {
        inputGoPortalActivated(st->handle, (char *)shortcut_id);
    }
}

static int portal_available(GDBusConnection *bus) {
    GError *err = NULL;
    GVariant *res = g_dbus_connection_call_sync(
        bus,
        "org.freedesktop.portal.Desktop",
        "/org/freedesktop/portal/desktop",
        "org.freedesktop.DBus.Properties",
        "Get",
        g_variant_new("(ss)", "org.freedesktop.portal.GlobalShortcuts", "version"),
        G_VARIANT_TYPE("(v)"),
        G_DBUS_CALL_FLAGS_NONE,
        1500,
        NULL,
        &err
    );
    if (err != NULL || res == NULL) {
        if (err) g_error_free(err);
        return 0;
    }
    g_variant_unref(res);
    return 1;
}

typedef struct {
    PortalState *st;
    char *req_path;
    guint sub;
    int done;
    int ok;
} CreateSync;

static void on_create_response(GDBusConnection *conn, const gchar *sender,
    const gchar *obj_path, const gchar *iface, const gchar *sig,
    GVariant *params, gpointer user_data) {
    (void)conn; (void)sender; (void)obj_path; (void)iface; (void)sig;
    CreateSync *cs = (CreateSync *)user_data;
    guint32 code = 1;
    GVariant *results = NULL;
    g_variant_get(params, "(u@a{sv})", &code, &results);
    if (code == 0 && results != NULL) {
        const char *sh = NULL;
        if (g_variant_lookup(results, "session_handle", "&s", &sh) && sh != NULL) {
            cs->st->session_handle = g_strdup(sh);
            cs->ok = 1;
        }
    }
    if (results) g_variant_unref(results);
    cs->done = 1;
}

static PortalState *portal_open(uintptr_t handle) {
    GError *err = NULL;
    GDBusConnection *bus = g_bus_get_sync(G_BUS_TYPE_SESSION, NULL, &err);
    if (!bus) {
        if (err) g_error_free(err);
        return NULL;
    }
    if (!portal_available(bus)) {
        g_object_unref(bus);
        return NULL;
    }
    PortalState *st = g_new0(PortalState, 1);
    st->handle = handle;
    st->bus = bus;
    st->ctx = g_main_context_new();
    st->loop = g_main_loop_new(st->ctx, FALSE);
    g_main_context_push_thread_default(st->ctx);

    char *token = g_strdup_printf("lesb_%u", (unsigned)g_random_int());
    CreateSync cs = {.st = st, .req_path = portal_call_create_session(bus, token)};
    g_free(token);
    if (!cs.req_path) {
        g_main_context_pop_thread_default(st->ctx);
        g_main_loop_unref(st->loop);
        g_main_context_unref(st->ctx);
        g_object_unref(bus);
        g_free(st);
        return NULL;
    }
    cs.sub = g_dbus_connection_signal_subscribe(
        bus,
        "org.freedesktop.portal.Desktop",
        "org.freedesktop.portal.Request",
        "Response",
        cs.req_path,
        NULL,
        G_DBUS_SIGNAL_FLAGS_NO_MATCH_RULE,
        on_create_response,
        &cs,
        NULL
    );
    gint64 deadline = g_get_monotonic_time() + 2500000;
    while (!cs.done && g_get_monotonic_time() < deadline) {
        g_main_context_iteration(st->ctx, TRUE);
    }
    g_dbus_connection_signal_unsubscribe(bus, cs.sub);
    g_free(cs.req_path);
    g_main_context_pop_thread_default(st->ctx);

    if (!cs.ok || !st->session_handle) {
        g_main_loop_unref(st->loop);
        g_main_context_unref(st->ctx);
        g_object_unref(bus);
        g_free(st);
        return NULL;
    }

    st->sub_id = g_dbus_connection_signal_subscribe(
        bus,
        "org.freedesktop.portal.Desktop",
        "org.freedesktop.portal.GlobalShortcuts",
        "Activated",
        "/org/freedesktop/portal/desktop",
        NULL,
        G_DBUS_SIGNAL_FLAGS_NONE,
        on_portal_activated,
        st,
        NULL
    );
    return st;
}

static void portal_run(PortalState *st) {
    g_main_context_push_thread_default(st->ctx);
    g_main_loop_run(st->loop);
    g_main_context_pop_thread_default(st->ctx);
}

static gboolean portal_quit_idle(gpointer data) {
    PortalState *st = (PortalState *)data;
    g_main_loop_quit(st->loop);
    return G_SOURCE_REMOVE;
}

static void portal_stop(PortalState *st) {
    if (!st) return;
    g_main_context_invoke(st->ctx, portal_quit_idle, st);
}

static void portal_bind(PortalState *st, const char **ids, const char **descs, const char **triggers, int count) {
    if (!st || !st->session_handle || count <= 0) return;
    GVariantBuilder list;
    g_variant_builder_init(&list, G_VARIANT_TYPE("a(sa{sv})"));
    for (int i = 0; i < count; i++) {
        GVariantBuilder props;
        g_variant_builder_init(&props, G_VARIANT_TYPE_VARDICT);
        g_variant_builder_add(&props, "{sv}", "description", g_variant_new_string(descs[i]));
        if (triggers[i] && triggers[i][0] != '\0') {
            g_variant_builder_add(&props, "{sv}", "preferred_trigger", g_variant_new_string(triggers[i]));
        }
        g_variant_builder_add(&list, "(sa{sv})", ids[i], &props);
    }
    GVariantBuilder opts;
    g_variant_builder_init(&opts, G_VARIANT_TYPE_VARDICT);
    GError *err = NULL;
    GVariant *res = g_dbus_connection_call_sync(
        st->bus,
        "org.freedesktop.portal.Desktop",
        "/org/freedesktop/portal/desktop",
        "org.freedesktop.portal.GlobalShortcuts",
        "BindShortcuts",
        g_variant_new("(oa(sa{sv})sa{sv})", st->session_handle, &list, "", &opts),
        G_VARIANT_TYPE("(o)"),
        G_DBUS_CALL_FLAGS_NONE,
        3000,
        NULL,
        &err
    );
    if (err) g_error_free(err);
    if (res) g_variant_unref(res);
}

static void portal_close(PortalState *st) {
    if (!st) return;
    if (st->sub_id) g_dbus_connection_signal_unsubscribe(st->bus, st->sub_id);
    g_free(st->session_handle);
    g_main_loop_unref(st->loop);
    g_main_context_unref(st->ctx);
    g_object_unref(st->bus);
    g_free(st);
}
*/
import "C"

import (
	"context"
	"errors"
	"runtime/cgo"
	"strings"
	"sync"
	"unsafe"
)

// PortalBackend uses org.freedesktop.portal.GlobalShortcuts over D-Bus on Wayland.
type PortalBackend struct {
	mu       sync.Mutex
	st       *C.PortalState
	bindings map[string]string
	pending  []ShortcutBinding
	onEvent  func(KeyEvent)
}

func NewPortalBackend() *PortalBackend {
	return &PortalBackend{bindings: make(map[string]string)}
}

func (b *PortalBackend) Name() string { return "portal" }

func (b *PortalBackend) SyncShortcuts(bindings []ShortcutBinding) error {
	b.mu.Lock()
	b.pending = append([]ShortcutBinding(nil), bindings...)
	b.bindings = make(map[string]string, len(bindings))
	for _, bind := range bindings {
		b.bindings[bind.ID] = bind.Shortcut
	}
	st := b.st
	b.mu.Unlock()

	if st == nil || len(bindings) == 0 {
		return nil
	}
	ids := make([]*C.char, len(bindings))
	descs := make([]*C.char, len(bindings))
	trigs := make([]*C.char, len(bindings))
	for i, bind := range bindings {
		ids[i] = C.CString(bind.ID)
		descs[i] = C.CString(bind.Description)
		trigs[i] = C.CString(toPortalTrigger(bind.Shortcut))
	}
	defer func() {
		for i := range bindings {
			C.free(unsafe.Pointer(ids[i]))
			C.free(unsafe.Pointer(descs[i]))
			C.free(unsafe.Pointer(trigs[i]))
		}
	}()
	C.portal_bind(st, &ids[0], &descs[0], &trigs[0], C.int(len(bindings)))
	return nil
}

func (b *PortalBackend) Start(ctx context.Context, onEvent func(KeyEvent)) error {
	h := cgo.NewHandle(b)
	defer h.Delete()

	st := C.portal_open(C.uintptr_t(h))
	if st == nil {
		return errors.New("Portal GlobalShortcuts no disponible en esta sesión Wayland")
	}
	b.mu.Lock()
	b.st = st
	b.onEvent = onEvent
	pending := append([]ShortcutBinding(nil), b.pending...)
	b.mu.Unlock()

	if len(pending) > 0 {
		_ = b.SyncShortcuts(pending)
	}

	done := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			C.portal_stop(st)
		case <-done:
		}
	}()

	C.portal_run(st)
	close(done)

	b.mu.Lock()
	b.st = nil
	b.mu.Unlock()
	C.portal_close(st)
	return nil
}

//export inputGoPortalActivated
func inputGoPortalActivated(handle C.uintptr_t, shortcutID *C.char) {
	b := cgo.Handle(handle).Value().(*PortalBackend)
	id := C.GoString(shortcutID)
	b.mu.Lock()
	shortcut := b.bindings[id]
	cb := b.onEvent
	b.mu.Unlock()
	if shortcut != "" && cb != nil {
		cb(KeyEvent{
			Shortcut: shortcut,
			Pressed:  true,
			Repeat:   false,
			Backend:  "portal",
		})
	}
}

func toPortalTrigger(shortcut string) string {
	parts := strings.Split(strings.ToLower(shortcut), "+")
	var out strings.Builder
	for i, p := range parts {
		if i < len(parts)-1 {
			switch p {
			case "ctrl":
				out.WriteString("<Control>")
			case "alt":
				out.WriteString("<Alt>")
			case "shift":
				out.WriteString("<Shift>")
			case "super":
				out.WriteString("<Super>")
			}
			continue
		}
		if strings.HasPrefix(p, "kp_") {
			out.WriteString("KP_")
			out.WriteString(strings.ToUpper(p[3:]))
		} else if len(p) > 1 {
			out.WriteString(strings.ToUpper(p[:1]) + p[1:])
		} else {
			out.WriteString(p)
		}
	}
	return out.String()
}
