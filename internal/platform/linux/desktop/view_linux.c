#include <errno.h>
#include <gtk/gtk.h>
#include <glib-unix.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/eventfd.h>
#include <unistd.h>
#include "view.h"
#include "_cgo_export.h"

struct BoardView {
    uintptr_t handle;
    GtkWidget *window;
    GtkWidget *stack;
    GtkWidget *scroll;
    GtkWidget *slots;
    GtkWidget *drop_zone;
    GtkWidget *drop_hint;
    GtkWidget *ghost_slot;
    GtkWidget *stop;
    GtkWidget *pause;
    GtkWidget *master_scale;
    GtkWidget *master_value;
    GtkWidget *search;
    GtkWidget *volume_dialog;
    GtkWidget *volume_master_scale;
    GtkWidget *status;
    int wake;
    guint wake_source;
    guint scroll_source;
    gboolean capturing_hotkey;

    /* Settings state mirrored from Go */
    gboolean global_enabled;
    char *backend_mode;
    char *sort_mode;
    char *assets_dir;
    char *backend_status;
    char *last_key;
    char *app_version;
    char *repo_url;
    GtkWidget *version_label;
    GtkWidget *repo_link;
    GtkWidget *settings_dialog;
    GtkWidget *settings_status_label;
    GtkWidget *settings_diag_label;
    GtkWidget *playback_combo;
    GtkWidget *stop_hotkey_entry;
    GtkWidget *limiter_switch;
    GtkWidget *max_sounds_scale;
    GtkWidget *max_sounds_value;
    int master_volume;
    int max_sounds;
    gboolean limiter;
    gboolean paused;
    char *playback_mode;
    char *stop_hotkey;
};

static gboolean close_window(GtkWidget *window, GdkEvent *event, gpointer data) {
    (void)window;
    (void)event;
    (void)data;
    board_quit();
    return TRUE;
}

static const char *base_key_from_keyval(guint keyval) {
    if (keyval >= GDK_KEY_F1 && keyval <= GDK_KEY_F12) {
        static char fbuf[8];
        g_snprintf(fbuf, sizeof(fbuf), "f%u", keyval - GDK_KEY_F1 + 1);
        return fbuf;
    }
    if (keyval >= GDK_KEY_KP_0 && keyval <= GDK_KEY_KP_9) {
        static char kbuf[8];
        g_snprintf(kbuf, sizeof(kbuf), "kp_%u", keyval - GDK_KEY_KP_0);
        return kbuf;
    }
    switch (keyval) {
    case GDK_KEY_KP_Insert: return "kp_0";
    case GDK_KEY_KP_End: return "kp_1";
    case GDK_KEY_KP_Down: return "kp_2";
    case GDK_KEY_KP_Page_Down: return "kp_3";
    case GDK_KEY_KP_Left: return "kp_4";
    case GDK_KEY_KP_Begin: return "kp_5";
    case GDK_KEY_KP_Right: return "kp_6";
    case GDK_KEY_KP_Home: return "kp_7";
    case GDK_KEY_KP_Up: return "kp_8";
    case GDK_KEY_KP_Page_Up: return "kp_9";
    case GDK_KEY_KP_Enter: return "kp_enter";
    case GDK_KEY_KP_Add: return "kp_add";
    case GDK_KEY_KP_Subtract: return "kp_sub";
    case GDK_KEY_KP_Multiply: return "kp_mul";
    case GDK_KEY_KP_Divide: return "kp_div";
    case GDK_KEY_KP_Decimal:
    case GDK_KEY_KP_Delete: return "kp_dec";
    case GDK_KEY_space: return "space";
    case GDK_KEY_Tab:
    case GDK_KEY_ISO_Left_Tab: return "tab";
    case GDK_KEY_Insert: return "insert";
    case GDK_KEY_Delete: return "delete";
    case GDK_KEY_Home: return "home";
    case GDK_KEY_End: return "end";
    case GDK_KEY_Page_Up: return "pageup";
    case GDK_KEY_Page_Down: return "pagedown";
    case GDK_KEY_Up: return "up";
    case GDK_KEY_Down: return "down";
    case GDK_KEY_Left: return "left";
    case GDK_KEY_Right: return "right";
    }
    gunichar ch = g_unichar_tolower(gdk_keyval_to_unicode(keyval));
    if ((ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9') ||
        ch == '-' || ch == '=' || ch == '[' || ch == ']' ||
        ch == ';' || ch == '\'' || ch == ',' || ch == '.' ||
        ch == '/' || ch == '\\' || ch == '`') {
        static char cbuf[2];
        cbuf[0] = (char)ch;
        cbuf[1] = '\0';
        return cbuf;
    }
    return NULL;
}

static gboolean shortcut_from_gdk_event(const GdkEventKey *event, char *buf, size_t len) {
    switch (event->keyval) {
    case GDK_KEY_Control_L: case GDK_KEY_Control_R:
    case GDK_KEY_Alt_L: case GDK_KEY_Alt_R:
    case GDK_KEY_Shift_L: case GDK_KEY_Shift_R:
    case GDK_KEY_Super_L: case GDK_KEY_Super_R:
    case GDK_KEY_Meta_L: case GDK_KEY_Meta_R:
    case GDK_KEY_Escape:
        return FALSE;
    }
    const char *base = base_key_from_keyval(event->keyval);
    if (!base) {
        return FALSE;
    }
    buf[0] = '\0';
    if (event->state & GDK_CONTROL_MASK) g_strlcat(buf, "ctrl+", len);
    if (event->state & GDK_MOD1_MASK) g_strlcat(buf, "alt+", len);
    if (event->state & GDK_SHIFT_MASK) g_strlcat(buf, "shift+", len);
    if (event->state & GDK_SUPER_MASK) g_strlcat(buf, "super+", len);
    g_strlcat(buf, base, len);
    return TRUE;
}

static gboolean key_pressed(GtkWidget *window, GdkEventKey *event, gpointer data) {
    (void)window;
    BoardView *view = data;
    if (view->capturing_hotkey) {
        return FALSE;
    }
    char buf[64];
    if (!shortcut_from_gdk_event(event, buf, sizeof(buf))) {
        return FALSE;
    }
    return boardGoKey(view->handle, buf);
}

static gboolean dispatch_wake(gint fd, GIOCondition condition, gpointer data) {
    (void)condition;
    BoardView *view = data;
    uint64_t pending;
    if (read(fd, &pending, sizeof pending) == sizeof pending) {
        boardGoWake(view->handle);
    }
    return G_SOURCE_CONTINUE;
}

static void import_response(GtkDialog *dialog, gint response, gpointer data) {
    BoardView *view = data;
    GSList *files = NULL;
    if (response == GTK_RESPONSE_ACCEPT) {
        files = gtk_file_chooser_get_filenames(GTK_FILE_CHOOSER(dialog));
    }
    gtk_widget_destroy(GTK_WIDGET(dialog));
    if (files != NULL) {
        size_t count = g_slist_length(files);
        char **paths = g_new(char *, count);
        size_t index = 0;
        for (GSList *file = files; file != NULL; file = file->next) {
            paths[index++] = file->data;
        }
        boardGoImport(view->handle, paths, count);
        g_free(paths);
        g_slist_free_full(files, g_free);
    }
}

static void open_import(GtkButton *button, gpointer data) {
    (void)button;
    BoardView *view = data;
    GtkWidget *dialog = gtk_file_chooser_dialog_new("Importar audio", GTK_WINDOW(view->window),
        GTK_FILE_CHOOSER_ACTION_OPEN, "Cancelar", GTK_RESPONSE_CANCEL,
        "Importar", GTK_RESPONSE_ACCEPT, NULL);
    gtk_window_set_modal(GTK_WINDOW(dialog), TRUE);
    gtk_window_set_destroy_with_parent(GTK_WINDOW(dialog), TRUE);
    gtk_file_chooser_set_local_only(GTK_FILE_CHOOSER(dialog), TRUE);
    gtk_file_chooser_set_select_multiple(GTK_FILE_CHOOSER(dialog), TRUE);
    GtkFileFilter *filter = gtk_file_filter_new();
    gtk_file_filter_set_name(filter, "Audio WAV, MP3 y OGG");
    gtk_file_filter_add_pattern(filter, "*.[Ww][Aa][Vv]");
    gtk_file_filter_add_pattern(filter, "*.[Mm][Pp]3");
    gtk_file_filter_add_pattern(filter, "*.[Oo][Gg][Gg]");
    gtk_file_chooser_add_filter(GTK_FILE_CHOOSER(dialog), filter);
    g_signal_connect(dialog, "response", G_CALLBACK(import_response), view);
    gtk_widget_show_all(dialog);
}

static void set_shortcut_label(GtkWidget *button, const char *shortcut_label) {
    char *label = (shortcut_label != NULL && *shortcut_label != '\0')
        ? g_strdup(shortcut_label)
        : g_strdup("Asignar tecla…");
    gtk_button_set_label(GTK_BUTTON(button), label);
    g_free(label);
    g_object_set_data_full(G_OBJECT(button), "shortcut", g_strdup(shortcut_label ? shortcut_label : ""), g_free);
}

static void save_shortcut(GtkWidget *dialog, BoardView *view, const char *key) {
    GtkWidget *button = g_object_get_data(G_OBJECT(dialog), "shortcut-button");
    int64_t id = (intptr_t)g_object_get_data(G_OBJECT(button), "sound-id");
    char *formatted = NULL;
    char *error = boardGoBind(view->handle, id, (char *)key, &formatted);
    if (error != NULL) {
        GtkWidget *feedback = g_object_get_data(G_OBJECT(dialog), "shortcut-feedback");
        gtk_label_set_text(GTK_LABEL(feedback), error);
        gtk_widget_show(feedback);
        free(error);
        if (formatted) free(formatted);
        return;
    }
    set_shortcut_label(button, formatted ? formatted : "");
    if (formatted) free(formatted);
    gtk_widget_destroy(dialog);
}

static gboolean capture_shortcut(GtkWidget *dialog, GdkEventKey *event, gpointer data) {
    BoardView *view = data;
    if (event->keyval == GDK_KEY_Escape) {
        gtk_widget_destroy(dialog);
        return TRUE;
    }
    char buf[64];
    if (!shortcut_from_gdk_event(event, buf, sizeof(buf))) {
        return TRUE;
    }
    save_shortcut(dialog, view, buf);
    return TRUE;
}

static void bind_destroyed(GtkWidget *dialog, gpointer data) {
    (void)dialog;
    BoardView *view = data;
    view->capturing_hotkey = FALSE;
    boardGoSetCapturing(view->handle, 0);
}

static void bind_response(GtkDialog *dialog, gint response, gpointer data) {
    if (response == GTK_RESPONSE_REJECT) {
        save_shortcut(GTK_WIDGET(dialog), data, "");
    } else {
        gtk_widget_destroy(GTK_WIDGET(dialog));
    }
}

static void open_bind(GtkButton *button, gpointer data) {
    BoardView *view = data;
    view->capturing_hotkey = TRUE;
    boardGoSetCapturing(view->handle, 1);

    GtkWidget *dialog = gtk_dialog_new_with_buttons("Asignar atajo (LiveSplit)", GTK_WINDOW(view->window),
        GTK_DIALOG_MODAL | GTK_DIALOG_DESTROY_WITH_PARENT,
        "Cancelar", GTK_RESPONSE_CANCEL, NULL);
    gtk_style_context_add_class(gtk_widget_get_style_context(dialog), "bind-dialog");
    const char *current = g_object_get_data(G_OBJECT(button), "shortcut");
    if (current != NULL && *current != '\0') {
        gtk_dialog_add_button(GTK_DIALOG(dialog), "Quitar atajo", GTK_RESPONSE_REJECT);
    }

    GtkWidget *content = gtk_dialog_get_content_area(GTK_DIALOG(dialog));
    gtk_container_set_border_width(GTK_CONTAINER(content), 16);
    gtk_box_set_spacing(GTK_BOX(content), 10);

    GtkWidget *capture_box = gtk_label_new("Presioná cualquier tecla o combinación…\n(F1–F12, Numpad, Ctrl/Alt/Shift + tecla · Esc cancela)");
    gtk_label_set_justify(GTK_LABEL(capture_box), GTK_JUSTIFY_CENTER);
    gtk_style_context_add_class(gtk_widget_get_style_context(capture_box), "capture-box");
    gtk_widget_set_can_focus(capture_box, TRUE);

    GtkWidget *feedback = gtk_label_new(NULL);
    gtk_label_set_line_wrap(GTK_LABEL(feedback), TRUE);
    gtk_label_set_xalign(GTK_LABEL(feedback), 0);
    gtk_style_context_add_class(gtk_widget_get_style_context(feedback), "error");
    gtk_widget_set_no_show_all(feedback, TRUE);

    gtk_box_pack_start(GTK_BOX(content), capture_box, FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(content), feedback, FALSE, FALSE, 0);

    g_object_set_data(G_OBJECT(dialog), "shortcut-button", button);
    g_object_set_data(G_OBJECT(dialog), "shortcut-feedback", feedback);
    g_signal_connect(dialog, "key-press-event", G_CALLBACK(capture_shortcut), view);
    g_signal_connect(dialog, "response", G_CALLBACK(bind_response), view);
    g_signal_connect(dialog, "destroy", G_CALLBACK(bind_destroyed), view);
    gtk_widget_show_all(dialog);
    gtk_widget_grab_focus(capture_box);
}

static void show_drop_hint(BoardView *view, gboolean visible) {
    GtkStyleContext *style = gtk_widget_get_style_context(view->drop_zone);
    if (visible) {
        gtk_style_context_add_class(style, "drop-active");
        gtk_widget_show(view->ghost_slot);
        board_scroll_to_last(view);
    } else {
        gtk_style_context_remove_class(style, "drop-active");
        gtk_widget_hide(view->ghost_slot);
    }
    gtk_revealer_set_reveal_child(GTK_REVEALER(view->drop_hint), visible);
}

static GdkAtom drop_target(GtkWidget *widget, GdkDragContext *context) {
    GdkDragAction actions = gdk_drag_context_get_actions(context);
    if (!(actions & (GDK_ACTION_COPY | GDK_ACTION_MOVE | GDK_ACTION_LINK | GDK_ACTION_DEFAULT))) {
        return GDK_NONE;
    }
    return gtk_drag_dest_find_target(widget, context, NULL);
}

static gboolean drag_motion(GtkWidget *widget, GdkDragContext *context, gint x, gint y, guint time, gpointer data) {
    (void)x; (void)y;
    gboolean accepted = drop_target(widget, context) != GDK_NONE;
    show_drop_hint(data, accepted);
    gdk_drag_status(context, accepted ? GDK_ACTION_COPY : 0, time);
    return TRUE;
}

static void drag_leave(GtkWidget *widget, GdkDragContext *context, guint time, gpointer data) {
    (void)widget; (void)context; (void)time;
    show_drop_hint(data, FALSE);
}

static gboolean drag_drop(GtkWidget *widget, GdkDragContext *context, gint x, gint y, guint time, gpointer data) {
    (void)x; (void)y;
    show_drop_hint(data, FALSE);
    GdkAtom target = drop_target(widget, context);
    if (target == GDK_NONE) {
        return FALSE;
    }
    gtk_drag_get_data(widget, context, target, time);
    return TRUE;
}

static void receive_drop(GtkWidget *widget, GdkDragContext *context, gint x, gint y,
    GtkSelectionData *selection, guint info, guint time, gpointer data) {
    (void)widget; (void)x; (void)y; (void)info;
    BoardView *view = data;
    char **uris = gtk_selection_data_get_uris(selection);
    gboolean success = FALSE;
    if (uris != NULL) {
        size_t count = g_strv_length(uris);
        char **paths = g_new0(char *, count);
        for (size_t i = 0; i < count; i++) {
            char *host = NULL;
            paths[i] = g_filename_from_uri(uris[i], &host, NULL);
            if (host != NULL && g_ascii_strcasecmp(host, "localhost") != 0) {
                g_clear_pointer(&paths[i], g_free);
            }
            g_free(host);
        }
        success = boardGoImport(view->handle, paths, count);
        for (size_t i = 0; i < count; i++) {
            g_free(paths[i]);
        }
        g_free(paths);
        g_strfreev(uris);
    }
    gtk_drag_finish(context, success, FALSE, time);
}

static void click_action(GtkButton *button, gpointer data) {
    BoardView *view = data;
    int action = (int)(intptr_t)g_object_get_data(G_OBJECT(button), "board-action");
    int64_t id = (intptr_t)g_object_get_data(G_OBJECT(button), "sound-id");
    boardGoAction(view->handle, action, id);
}

static void settings_changed(GtkWidget *widget, gpointer data);
static void open_edit_sound(GtkButton *button, gpointer data);

static void click_edit(GtkButton *button, gpointer data) {
    open_edit_sound(button, data);
}

static void menu_item_action(GtkMenuItem *item, gpointer data) {
    BoardView *view = data;
    int action = (int)(intptr_t)g_object_get_data(G_OBJECT(item), "board-action");
    int64_t id = (intptr_t)g_object_get_data(G_OBJECT(item), "sound-id");
    if (action == 100) {
        GtkWidget *edit = g_object_get_data(G_OBJECT(item), "edit-button");
        click_edit(GTK_BUTTON(edit), view);
    } else if (action == 101) {
        GtkWidget *key = g_object_get_data(G_OBJECT(item), "key-button");
        open_bind(GTK_BUTTON(key), view);
    } else {
        boardGoAction(view->handle, action, id);
    }
}

static void open_slot_menu(GtkButton *button, gpointer data) {
    BoardView *view = data;
    int64_t id = (intptr_t)g_object_get_data(G_OBJECT(button), "sound-id");
    GtkWidget *slot = g_object_get_data(G_OBJECT(button), "slot-widget");
    GtkWidget *menu = gtk_menu_new();
    const char *labels[] = {"Edit sound", "Set hotkey", "Duplicate", "Show in folder", "Move left", "Move right", "Remove"};
    const int actions[] = {100, 101, BOARD_DUPLICATE, BOARD_OPEN_SOUND, BOARD_MOVE_LEFT, BOARD_MOVE_RIGHT, BOARD_REMOVE};
    for (size_t i = 0; i < G_N_ELEMENTS(labels); i++) {
        GtkWidget *item = gtk_menu_item_new_with_label(labels[i]);
        g_object_set_data(G_OBJECT(item), "board-action", (gpointer)(intptr_t)actions[i]);
        g_object_set_data(G_OBJECT(item), "sound-id", (gpointer)(intptr_t)id);
        g_object_set_data(G_OBJECT(item), "edit-button", g_object_get_data(G_OBJECT(slot), "edit-button"));
        g_object_set_data(G_OBJECT(item), "key-button", g_object_get_data(G_OBJECT(slot), "key-button"));
        g_signal_connect(item, "activate", G_CALLBACK(menu_item_action), view);
        gtk_menu_shell_append(GTK_MENU_SHELL(menu), item);
    }
    gtk_widget_show_all(menu);
    gtk_menu_popup_at_pointer(GTK_MENU(menu), NULL);
}

static gboolean filter_slot(GtkFlowBoxChild *child, gpointer data) {
    BoardView *view = data;
    if (!view->search) return TRUE;
    const char *query = gtk_entry_get_text(GTK_ENTRY(view->search));
    if (!query || !*query) return TRUE;
    GtkWidget *slot = gtk_bin_get_child(GTK_BIN(child));
    const char *name = g_object_get_data(G_OBJECT(slot), "sound-name");
    char *folded_name = g_utf8_casefold(name ? name : "", -1);
    char *folded_query = g_utf8_casefold(query, -1);
    gboolean found = strstr(folded_name, folded_query) != NULL;
    g_free(folded_name);
    g_free(folded_query);
    return found;
}

static void search_changed(GtkEditable *editable, gpointer data) {
    (void)editable;
    BoardView *view = data;
    gtk_flow_box_invalidate_filter(GTK_FLOW_BOX(view->slots));
}

static void volume_clip_changed(GtkRange *range, gpointer data) {
    GtkWidget *slider = GTK_WIDGET(range);
    BoardView *view = data;
    int64_t id = (intptr_t)g_object_get_data(G_OBJECT(slider), "sound-id");
    int volume = (int)gtk_range_get_value(range);
    GtkWidget *value = g_object_get_data(G_OBJECT(slider), "volume-value");
    GtkWidget *effective = g_object_get_data(G_OBJECT(slider), "effective-value");
    int master = view->master_scale ? (int)gtk_range_get_value(GTK_RANGE(view->master_scale)) : view->master_volume;
    char text[32];
    g_snprintf(text, sizeof(text), "%d%%", volume);
    gtk_label_set_text(GTK_LABEL(value), text);
    g_snprintf(text, sizeof(text), "%d%% effective", (master * volume) / 100);
    gtk_label_set_text(GTK_LABEL(effective), text);
    boardGoSetClipVolume(view->handle, id, volume);
}

static void master_volume_changed(GtkRange *range, gpointer data) {
    BoardView *view = data;
    int master = (int)gtk_range_get_value(range);
    if (range == GTK_RANGE(view->master_scale)) {
        settings_changed(GTK_WIDGET(range), view);
    } else if (view->master_scale) {
        gtk_range_set_value(GTK_RANGE(view->master_scale), master);
    }
    if (!view->volume_dialog) return;
    GPtrArray *sliders = g_object_get_data(G_OBJECT(view->volume_dialog), "volume-sliders");
    if (!sliders) return;
    for (guint i = 0; i < sliders->len; i++) {
        GtkWidget *slider = g_ptr_array_index(sliders, i);
        int volume = (int)gtk_range_get_value(GTK_RANGE(slider));
        GtkWidget *effective = g_object_get_data(G_OBJECT(slider), "effective-value");
        char text[32];
        g_snprintf(text, sizeof(text), "%d%% effective", (master * volume) / 100);
        gtk_label_set_text(GTK_LABEL(effective), text);
    }
}

static void reset_all_volumes(GtkButton *button, gpointer data) {
    (void)button;
    GtkWidget *dialog = data;
    BoardView *view = g_object_get_data(G_OBJECT(dialog), "board-view");
    if (view->volume_master_scale) {
        gtk_range_set_value(GTK_RANGE(view->volume_master_scale), 100);
    }
    GPtrArray *sliders = g_object_get_data(G_OBJECT(dialog), "volume-sliders");
    for (guint i = 0; sliders && i < sliders->len; i++) {
        gtk_range_set_value(GTK_RANGE(g_ptr_array_index(sliders, i)), 100);
    }
}

static void volume_dialog_destroyed(GtkWidget *dialog, gpointer data) {
    (void)dialog;
    BoardView *view = data;
    view->volume_dialog = NULL;
    view->volume_master_scale = NULL;
}

static void open_volume(GtkButton *button, gpointer data) {
    (void)button;
    BoardView *view = data;
    if (view->volume_dialog) {
        gtk_window_present(GTK_WINDOW(view->volume_dialog));
        return;
    }
    GtkWidget *dialog = gtk_dialog_new_with_buttons("Volume", GTK_WINDOW(view->window),
        GTK_DIALOG_MODAL | GTK_DIALOG_DESTROY_WITH_PARENT, "Close", GTK_RESPONSE_CLOSE, NULL);
    view->volume_dialog = dialog;
    gtk_window_set_default_size(GTK_WINDOW(dialog), 560, 500);
    gtk_style_context_add_class(gtk_widget_get_style_context(dialog), "settings-dialog");
    GtkWidget *content = gtk_dialog_get_content_area(GTK_DIALOG(dialog));
    gtk_container_set_border_width(GTK_CONTAINER(content), 18);
    gtk_box_set_spacing(GTK_BOX(content), 10);
    GPtrArray *sliders = g_ptr_array_new();
    g_object_set_data_full(G_OBJECT(dialog), "volume-sliders", sliders, (GDestroyNotify)g_ptr_array_unref);

    GtkWidget *master_row = gtk_box_new(GTK_ORIENTATION_HORIZONTAL, 12);
    GtkWidget *master_label = gtk_label_new("Master volume");
    gtk_label_set_xalign(GTK_LABEL(master_label), 0);
    GtkWidget *master_scale = gtk_scale_new_with_range(GTK_ORIENTATION_HORIZONTAL, 0, 100, 1);
    view->volume_master_scale = master_scale;
    g_object_set_data(G_OBJECT(dialog), "board-view", view);
    gtk_range_set_value(GTK_RANGE(master_scale), view->master_volume);
    gtk_scale_set_draw_value(GTK_SCALE(master_scale), TRUE);
    gtk_widget_set_hexpand(master_scale, TRUE);
    gtk_box_pack_start(GTK_BOX(master_row), master_label, FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(master_row), master_scale, TRUE, TRUE, 0);
    gtk_box_pack_start(GTK_BOX(content), master_row, FALSE, FALSE, 0);
    g_signal_connect(master_scale, "value-changed", G_CALLBACK(master_volume_changed), view);
    GtkWidget *reset = gtk_button_new_with_label("Reset all to 100%");
    gtk_widget_set_halign(reset, GTK_ALIGN_END);
    gtk_box_pack_start(GTK_BOX(content), reset, FALSE, FALSE, 0);

    GtkWidget *scroll = gtk_scrolled_window_new(NULL, NULL);
    gtk_scrolled_window_set_policy(GTK_SCROLLED_WINDOW(scroll), GTK_POLICY_NEVER, GTK_POLICY_AUTOMATIC);
    GtkWidget *rows = gtk_box_new(GTK_ORIENTATION_VERTICAL, 8);
    gtk_container_add(GTK_CONTAINER(scroll), rows);
    gtk_box_pack_start(GTK_BOX(content), scroll, TRUE, TRUE, 0);
    GList *children = gtk_container_get_children(GTK_CONTAINER(view->slots));
    for (GList *item = children; item; item = item->next) {
        GtkWidget *child = GTK_WIDGET(item->data);
        if (child == view->ghost_slot) continue;
        GtkWidget *slot = gtk_bin_get_child(GTK_BIN(child));
        int64_t id = (intptr_t)g_object_get_data(G_OBJECT(slot), "sound-id");
        int volume = (intptr_t)g_object_get_data(G_OBJECT(slot), "clip-volume");
        const char *name = g_object_get_data(G_OBJECT(slot), "sound-name");
        GtkWidget *row = gtk_box_new(GTK_ORIENTATION_HORIZONTAL, 8);
        GtkWidget *title = gtk_label_new(name ? name : "Sound");
        gtk_label_set_xalign(GTK_LABEL(title), 0);
        gtk_label_set_ellipsize(GTK_LABEL(title), PANGO_ELLIPSIZE_END);
        gtk_widget_set_size_request(title, 130, -1);
        GtkWidget *slider = gtk_scale_new_with_range(GTK_ORIENTATION_HORIZONTAL, 0, 100, 1);
        gtk_range_set_value(GTK_RANGE(slider), volume);
        gtk_scale_set_draw_value(GTK_SCALE(slider), FALSE);
        gtk_widget_set_hexpand(slider, TRUE);
        GtkWidget *value = gtk_label_new("");
        GtkWidget *effective = gtk_label_new("");
        gtk_widget_set_size_request(effective, 100, -1);
        g_object_set_data(G_OBJECT(slider), "sound-id", (gpointer)(intptr_t)id);
        g_object_set_data(G_OBJECT(slider), "volume-value", value);
        g_object_set_data(G_OBJECT(slider), "effective-value", effective);
        g_ptr_array_add(sliders, slider);
        char value_text[32];
        g_snprintf(value_text, sizeof(value_text), "%d%%", volume);
        gtk_label_set_text(GTK_LABEL(value), value_text);
        g_snprintf(value_text, sizeof(value_text), "%d%% effective",
            (view->master_volume * volume) / 100);
        gtk_label_set_text(GTK_LABEL(effective), value_text);
        gtk_box_pack_start(GTK_BOX(row), title, FALSE, FALSE, 0);
        gtk_box_pack_start(GTK_BOX(row), slider, TRUE, TRUE, 0);
        gtk_box_pack_start(GTK_BOX(row), value, FALSE, FALSE, 0);
        gtk_box_pack_start(GTK_BOX(row), effective, FALSE, FALSE, 0);
        gtk_box_pack_start(GTK_BOX(rows), row, FALSE, FALSE, 0);
        g_signal_connect(slider, "value-changed", G_CALLBACK(volume_clip_changed), view);
    }
    g_list_free(children);
    g_signal_connect(reset, "clicked", G_CALLBACK(reset_all_volumes), dialog);
    g_signal_connect(dialog, "destroy", G_CALLBACK(volume_dialog_destroyed), view);
    g_signal_connect(dialog, "response", G_CALLBACK(gtk_widget_destroy), NULL);
    gtk_widget_show_all(dialog);
}

static void update_trim_labels(GtkRange *range, gpointer data) {
    GtkWidget *dialog = data;
    GtkWidget *start = g_object_get_data(G_OBJECT(dialog), "trim-start");
    GtkWidget *end = g_object_get_data(G_OBJECT(dialog), "trim-end");
    GtkWidget *start_value = g_object_get_data(G_OBJECT(dialog), "start-value");
    GtkWidget *end_value = g_object_get_data(G_OBJECT(dialog), "end-value");
    GtkWidget *wave = g_object_get_data(G_OBJECT(dialog), "waveform");
    char text[24];
    g_snprintf(text, sizeof(text), "%.1fs", gtk_range_get_value(GTK_RANGE(start)) / 1000.0);
    gtk_label_set_text(GTK_LABEL(start_value), text);
    g_snprintf(text, sizeof(text), "%.1fs", gtk_range_get_value(GTK_RANGE(end)) / 1000.0);
    gtk_label_set_text(GTK_LABEL(end_value), text);
    gtk_widget_queue_draw(wave);
    (void)range;
}

static gboolean draw_waveform(GtkWidget *widget, cairo_t *cr, gpointer data) {
    GtkWidget *dialog = data;
    GtkWidget *start = g_object_get_data(G_OBJECT(dialog), "trim-start");
    GtkWidget *end = g_object_get_data(G_OBJECT(dialog), "trim-end");
    double width = gtk_widget_get_allocated_width(widget);
    double height = gtk_widget_get_allocated_height(widget);
    double middle = height / 2.0;
    double first = gtk_range_get_value(GTK_RANGE(start)) / 60000.0 * width;
    double last = gtk_range_get_value(GTK_RANGE(end)) / 60000.0 * width;
    cairo_set_source_rgb(cr, 0.06, 0.06, 0.08);
    cairo_paint(cr);
    for (int x = 2; x < (int)width; x += 5) {
        int peak = 8 + ((x * 37 + (x / 7) * 13) % 38);
        if (x >= first && x <= last) cairo_set_source_rgb(cr, 0.68, 0.55, 1.0);
        else cairo_set_source_rgb(cr, 0.40, 0.33, 0.54);
        cairo_rectangle(cr, x, middle - peak / 2.0, 2, peak);
        cairo_fill(cr);
    }
    cairo_set_source_rgb(cr, 0.78, 0.66, 1.0);
    cairo_set_line_width(cr, 2);
    cairo_move_to(cr, first, 0);
    cairo_line_to(cr, first, height);
    cairo_move_to(cr, last, 0);
    cairo_line_to(cr, last, height);
    cairo_stroke(cr);
    return FALSE;
}

static GtkWidget *make_time_scale(const char *label, GtkWidget *dialog, GtkWidget *content,
    const char *scale_key, const char *value_key, int value) {
    GtkWidget *row = gtk_box_new(GTK_ORIENTATION_HORIZONTAL, 8);
    GtkWidget *caption = gtk_label_new(label);
    GtkWidget *scale = gtk_scale_new_with_range(GTK_ORIENTATION_HORIZONTAL, 0, 60000, 100);
    GtkWidget *readout = gtk_label_new("0.0s");
    gtk_scale_set_draw_value(GTK_SCALE(scale), FALSE);
    gtk_range_set_value(GTK_RANGE(scale), value);
    gtk_widget_set_hexpand(scale, TRUE);
    gtk_box_pack_start(GTK_BOX(row), caption, FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(row), scale, TRUE, TRUE, 0);
    gtk_box_pack_start(GTK_BOX(row), readout, FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(content), row, FALSE, FALSE, 0);
    g_object_set_data(G_OBJECT(dialog), scale_key, scale);
    g_object_set_data(G_OBJECT(dialog), value_key, readout);
    return scale;
}

static void preview_edit_sound(GtkButton *button, gpointer data) {
    (void)button;
    GtkWidget *dialog = data;
    BoardView *view = g_object_get_data(G_OBJECT(dialog), "board-view");
    int64_t id = (intptr_t)g_object_get_data(G_OBJECT(dialog), "sound-id");
    GtkWidget *name = g_object_get_data(G_OBJECT(dialog), "sound-name");
    GtkWidget *volume = g_object_get_data(G_OBJECT(dialog), "clip-volume");
    GtkWidget *start = g_object_get_data(G_OBJECT(dialog), "trim-start");
    GtkWidget *end = g_object_get_data(G_OBJECT(dialog), "trim-end");
    GtkWidget *fade_in = g_object_get_data(G_OBJECT(dialog), "fade-in");
    GtkWidget *fade_out = g_object_get_data(G_OBJECT(dialog), "fade-out");
    GtkWidget *loop = g_object_get_data(G_OBJECT(dialog), "loop");
    GtkWidget *mode = g_object_get_data(G_OBJECT(dialog), "sound-mode");
    const char *mode_id = gtk_combo_box_get_active_id(GTK_COMBO_BOX(mode));
    int start_ms = (int)gtk_range_get_value(GTK_RANGE(start));
    int end_ms = (int)gtk_range_get_value(GTK_RANGE(end));
    boardGoPreviewSound(view->handle, id, (char *)gtk_entry_get_text(GTK_ENTRY(name)),
        (int)gtk_range_get_value(GTK_RANGE(volume)), start_ms,
        end_ms >= 60000 ? 0 : end_ms,
        gtk_toggle_button_get_active(GTK_TOGGLE_BUTTON(fade_in)) ? 100 : 0,
        gtk_toggle_button_get_active(GTK_TOGGLE_BUTTON(fade_out)) ? 100 : 0,
        gtk_toggle_button_get_active(GTK_TOGGLE_BUTTON(loop)) ? 1 : 0,
        (char *)(mode_id && strcmp(mode_id, "global") != 0 ? mode_id : ""));
}

static void reset_trim(GtkButton *button, gpointer data) {
    (void)button;
    GtkWidget *dialog = data;
    gtk_range_set_value(GTK_RANGE(g_object_get_data(G_OBJECT(dialog), "trim-start")), 0);
    gtk_range_set_value(GTK_RANGE(g_object_get_data(G_OBJECT(dialog), "trim-end")), 60000);
}

static void save_edit_sound(GtkButton *button, gpointer data);

static void edit_response(GtkDialog *dialog, gint response, gpointer data) {
    (void)data;
    if (response == GTK_RESPONSE_ACCEPT) save_edit_sound(NULL, dialog);
    else if (response != GTK_RESPONSE_APPLY) gtk_widget_destroy(GTK_WIDGET(dialog));
}

static void save_edit_sound(GtkButton *button, gpointer data) {
    (void)button;
    GtkWidget *dialog = data;
    BoardView *view = g_object_get_data(G_OBJECT(dialog), "board-view");
    int64_t id = (intptr_t)g_object_get_data(G_OBJECT(dialog), "sound-id");
    GtkWidget *name = g_object_get_data(G_OBJECT(dialog), "sound-name");
    GtkWidget *volume = g_object_get_data(G_OBJECT(dialog), "clip-volume");
    GtkWidget *start = g_object_get_data(G_OBJECT(dialog), "trim-start");
    GtkWidget *end = g_object_get_data(G_OBJECT(dialog), "trim-end");
    GtkWidget *fade_in = g_object_get_data(G_OBJECT(dialog), "fade-in");
    GtkWidget *fade_out = g_object_get_data(G_OBJECT(dialog), "fade-out");
    GtkWidget *loop = g_object_get_data(G_OBJECT(dialog), "loop");
    GtkWidget *mode = g_object_get_data(G_OBJECT(dialog), "sound-mode");
    GtkWidget *error_label = g_object_get_data(G_OBJECT(dialog), "edit-error");
    int start_ms = (int)gtk_range_get_value(GTK_RANGE(start));
    int end_ms = (int)gtk_range_get_value(GTK_RANGE(end));
    const char *mode_id = gtk_combo_box_get_active_id(GTK_COMBO_BOX(mode));
    char *error = boardGoSaveSound(view->handle, id,
        (char *)gtk_entry_get_text(GTK_ENTRY(name)),
        (int)gtk_range_get_value(GTK_RANGE(volume)), start_ms,
        end_ms >= 60000 ? 0 : end_ms,
        gtk_toggle_button_get_active(GTK_TOGGLE_BUTTON(fade_in)) ? 100 : 0,
        gtk_toggle_button_get_active(GTK_TOGGLE_BUTTON(fade_out)) ? 100 : 0,
        gtk_toggle_button_get_active(GTK_TOGGLE_BUTTON(loop)) ? 1 : 0,
        (char *)(mode_id && strcmp(mode_id, "global") != 0 ? mode_id : ""));
    if (error != NULL) {
        gtk_label_set_text(GTK_LABEL(error_label), error);
        gtk_widget_show(error_label);
        free(error);
        return;
    }
    gtk_widget_destroy(dialog);
}

static void open_edit_sound(GtkButton *button, gpointer data) {
    BoardView *view = data;
    int64_t id = (intptr_t)g_object_get_data(G_OBJECT(button), "sound-id");
    char *name = NULL, *filename = NULL;
    int volume = 100, start = 0, end = 0, fade_in = 0, fade_out = 0, loop = 0;
    char *playback_mode = NULL;
    char *error = boardGoGetSound(view->handle, id, &name, &filename,
        &volume, &start, &end, &fade_in, &fade_out, &loop, &playback_mode);
    if (error != NULL) {
        gtk_label_set_text(GTK_LABEL(view->status), error);
        free(error);
        free(name);
        free(filename);
        free(playback_mode);
        return;
    }

    GtkWidget *dialog = gtk_dialog_new_with_buttons("Edit sound", GTK_WINDOW(view->window),
        GTK_DIALOG_MODAL | GTK_DIALOG_DESTROY_WITH_PARENT,
        "Cancel", GTK_RESPONSE_CANCEL, "Save changes", GTK_RESPONSE_ACCEPT, NULL);
    gtk_window_set_default_size(GTK_WINDOW(dialog), 560, -1);
    gtk_style_context_add_class(gtk_widget_get_style_context(dialog), "settings-dialog");
    GtkWidget *content = gtk_dialog_get_content_area(GTK_DIALOG(dialog));
    gtk_container_set_border_width(GTK_CONTAINER(content), 18);
    gtk_box_set_spacing(GTK_BOX(content), 10);
    g_object_set_data(G_OBJECT(dialog), "board-view", view);
    g_object_set_data(G_OBJECT(dialog), "sound-id", (gpointer)(intptr_t)id);

    GtkWidget *intro = gtk_label_new("Configure how this sound is played.");
    gtk_label_set_xalign(GTK_LABEL(intro), 0);
    gtk_style_context_add_class(gtk_widget_get_style_context(intro), "muted");
    gtk_box_pack_start(GTK_BOX(content), intro, FALSE, FALSE, 0);
    GtkWidget *name_label = gtk_label_new("Sound name");
    gtk_label_set_xalign(GTK_LABEL(name_label), 0);
    GtkWidget *name_entry = gtk_entry_new();
    gtk_entry_set_text(GTK_ENTRY(name_entry), name);
    gtk_box_pack_start(GTK_BOX(content), name_label, FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(content), name_entry, FALSE, FALSE, 0);
    g_object_set_data(G_OBJECT(dialog), "sound-name", name_entry);
    char *file_line = g_strdup_printf("%s · audio file preserved", filename);
    GtkWidget *file_label = gtk_label_new(file_line);
    g_free(file_line);
    gtk_label_set_xalign(GTK_LABEL(file_label), 0);
    gtk_style_context_add_class(gtk_widget_get_style_context(file_label), "muted");
    gtk_box_pack_start(GTK_BOX(content), file_label, FALSE, FALSE, 0);

    GtkWidget *preview_row = gtk_box_new(GTK_ORIENTATION_HORIZONTAL, 8);
    GtkWidget *preview_title = gtk_label_new("Preview & trim");
    gtk_label_set_xalign(GTK_LABEL(preview_title), 0);
    GtkWidget *preview = gtk_button_new_with_label("▶ Preview");
    g_object_set_data(G_OBJECT(preview), "board-view", view);
    g_object_set_data(G_OBJECT(preview), "sound-id", (gpointer)(intptr_t)id);
    g_signal_connect(preview, "clicked", G_CALLBACK(preview_edit_sound), dialog);
    gtk_box_pack_start(GTK_BOX(preview_row), preview_title, TRUE, TRUE, 0);
    gtk_box_pack_start(GTK_BOX(preview_row), preview, FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(content), preview_row, FALSE, FALSE, 0);
    GtkWidget *wave = gtk_drawing_area_new();
    gtk_widget_set_size_request(wave, -1, 84);
    gtk_style_context_add_class(gtk_widget_get_style_context(wave), "waveform");
    gtk_box_pack_start(GTK_BOX(content), wave, FALSE, FALSE, 0);
    int displayed_end = end > 0 ? end : 60000;
    GtkWidget *start_scale = make_time_scale("Start", dialog, content, "trim-start", "start-value", start);
    GtkWidget *end_scale = make_time_scale("End", dialog, content, "trim-end", "end-value", displayed_end);
    g_object_set_data(G_OBJECT(dialog), "waveform", wave);
    g_signal_connect(start_scale, "value-changed", G_CALLBACK(update_trim_labels), dialog);
    g_signal_connect(end_scale, "value-changed", G_CALLBACK(update_trim_labels), dialog);
    g_signal_connect(wave, "draw", G_CALLBACK(draw_waveform), dialog);
    update_trim_labels(GTK_RANGE(start_scale), dialog);

    GtkWidget *clip_title = gtk_label_new("Clip volume");
    gtk_label_set_xalign(GTK_LABEL(clip_title), 0);
    GtkWidget *clip_row = gtk_box_new(GTK_ORIENTATION_HORIZONTAL, 8);
    GtkWidget *clip_scale = gtk_scale_new_with_range(GTK_ORIENTATION_HORIZONTAL, 0, 100, 1);
    gtk_range_set_value(GTK_RANGE(clip_scale), volume);
    gtk_scale_set_draw_value(GTK_SCALE(clip_scale), TRUE);
    gtk_scale_set_value_pos(GTK_SCALE(clip_scale), GTK_POS_RIGHT);
    gtk_widget_set_hexpand(clip_scale, TRUE);
    gtk_box_pack_start(GTK_BOX(clip_row), clip_scale, TRUE, TRUE, 0);
    gtk_box_pack_start(GTK_BOX(content), clip_title, FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(content), clip_row, FALSE, FALSE, 0);
    g_object_set_data(G_OBJECT(dialog), "clip-volume", clip_scale);

    GtkWidget *options = gtk_box_new(GTK_ORIENTATION_HORIZONTAL, 12);
    GtkWidget *fade_in_toggle = gtk_check_button_new_with_label("Fade in");
    GtkWidget *fade_out_toggle = gtk_check_button_new_with_label("Fade out");
    GtkWidget *loop_toggle = gtk_check_button_new_with_label("Loop");
    gtk_toggle_button_set_active(GTK_TOGGLE_BUTTON(fade_in_toggle), fade_in > 0);
    gtk_toggle_button_set_active(GTK_TOGGLE_BUTTON(fade_out_toggle), fade_out > 0);
    gtk_toggle_button_set_active(GTK_TOGGLE_BUTTON(loop_toggle), loop != 0);
    gtk_box_pack_start(GTK_BOX(options), fade_in_toggle, FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(options), fade_out_toggle, FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(options), loop_toggle, FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(content), options, FALSE, FALSE, 0);
    g_object_set_data(G_OBJECT(dialog), "fade-in", fade_in_toggle);
    g_object_set_data(G_OBJECT(dialog), "fade-out", fade_out_toggle);
    g_object_set_data(G_OBJECT(dialog), "loop", loop_toggle);
    GtkWidget *behavior_label = gtk_label_new("When triggered while playing");
    gtk_label_set_xalign(GTK_LABEL(behavior_label), 0);
    GtkWidget *behavior = gtk_combo_box_text_new();
    gtk_combo_box_text_append(GTK_COMBO_BOX_TEXT(behavior), "global", "Use global");
    gtk_combo_box_text_append(GTK_COMBO_BOX_TEXT(behavior), "overlap", "Overlap");
    gtk_combo_box_text_append(GTK_COMBO_BOX_TEXT(behavior), "interrupt", "Interrupt");
    gtk_combo_box_text_append(GTK_COMBO_BOX_TEXT(behavior), "ignore", "Ignore");
    gtk_combo_box_text_append(GTK_COMBO_BOX_TEXT(behavior), "queue", "Queue");
    gtk_combo_box_set_active_id(GTK_COMBO_BOX(behavior),
        playback_mode && *playback_mode ? playback_mode : "global");
    gtk_box_pack_start(GTK_BOX(content), behavior_label, FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(content), behavior, FALSE, FALSE, 0);
    g_object_set_data(G_OBJECT(dialog), "sound-mode", behavior);
    GtkWidget *hint = gtk_label_new("Waveform is illustrative · trim and fades require a compatible WAV on Linux.");
    gtk_label_set_xalign(GTK_LABEL(hint), 0);
    gtk_style_context_add_class(gtk_widget_get_style_context(hint), "muted");
    gtk_box_pack_start(GTK_BOX(content), hint, FALSE, FALSE, 0);

    GtkWidget *preserve = gtk_label_new("✓ Original audio is preserved. Changes only affect playback.");
    gtk_label_set_xalign(GTK_LABEL(preserve), 0);
    gtk_style_context_add_class(gtk_widget_get_style_context(preserve), "muted");
    gtk_box_pack_start(GTK_BOX(content), preserve, FALSE, FALSE, 0);
    GtkWidget *edit_error = gtk_label_new("");
    gtk_label_set_xalign(GTK_LABEL(edit_error), 0);
    gtk_style_context_add_class(gtk_widget_get_style_context(edit_error), "error");
    gtk_widget_set_no_show_all(edit_error, TRUE);
    gtk_box_pack_start(GTK_BOX(content), edit_error, FALSE, FALSE, 0);
    g_object_set_data(G_OBJECT(dialog), "edit-error", edit_error);
    GtkWidget *reset = gtk_button_new_with_label("Reset trim");
    gtk_dialog_add_action_widget(GTK_DIALOG(dialog), reset, GTK_RESPONSE_APPLY);
    g_signal_connect(reset, "clicked", G_CALLBACK(reset_trim), dialog);
    g_signal_connect(dialog, "response", G_CALLBACK(edit_response), view);
    gtk_widget_show_all(dialog);
    free(name);
    free(filename);
    free(playback_mode);
}

static void click_stop(GtkButton *button, gpointer data) {
    (void)button;
    BoardView *view = data;
    boardGoAction(view->handle, BOARD_STOP, 0);
}

static void click_pause(GtkButton *button, gpointer data) {
    BoardView *view = data;
    int state = boardGoTogglePause(view->handle);
    if (state < 0) return;
    view->paused = state != 0;
    gtk_button_set_label(button, view->paused ? "Resume" : "Pause");
}

static void settings_changed(GtkWidget *widget, gpointer data) {
    (void)widget;
    BoardView *view = data;
    GtkWidget *sw = view->settings_dialog ? g_object_get_data(G_OBJECT(view->settings_dialog), "global-switch") : NULL;
    GtkWidget *be = view->settings_dialog ? g_object_get_data(G_OBJECT(view->settings_dialog), "backend-combo") : NULL;
    GtkWidget *so = view->settings_dialog ? g_object_get_data(G_OBJECT(view->settings_dialog), "sort-combo") : NULL;
    GtkWidget *limiter_switch = view->settings_dialog
        ? g_object_get_data(G_OBJECT(view->settings_dialog), "limiter-switch") : NULL;
    const char *backend_id = be ? gtk_combo_box_get_active_id(GTK_COMBO_BOX(be)) : view->backend_mode;
    const char *sort_id = so ? gtk_combo_box_get_active_id(GTK_COMBO_BOX(so)) : view->sort_mode;
    const char *playback_id = view->playback_combo
        ? gtk_combo_box_get_active_id(GTK_COMBO_BOX(view->playback_combo)) : view->playback_mode;
    const char *stop_hotkey = view->stop_hotkey_entry
        ? gtk_entry_get_text(GTK_ENTRY(view->stop_hotkey_entry)) : view->stop_hotkey;
    gboolean global_on = sw ? gtk_switch_get_active(GTK_SWITCH(sw)) : view->global_enabled;
    int master = view->master_scale ? (int)gtk_range_get_value(GTK_RANGE(view->master_scale)) : view->master_volume;
    int max_sounds = view->max_sounds_scale
        ? (int)gtk_range_get_value(GTK_RANGE(view->max_sounds_scale)) : view->max_sounds;
    gboolean limiter = limiter_switch
        ? gtk_switch_get_active(GTK_SWITCH(limiter_switch)) : view->limiter;
    if (view->max_sounds_value) {
        char text[16];
        g_snprintf(text, sizeof(text), "%d", max_sounds);
        gtk_label_set_text(GTK_LABEL(view->max_sounds_value), text);
    }
    if (view->master_value) {
        char text[16];
        g_snprintf(text, sizeof(text), "%d%%", master);
        gtk_label_set_text(GTK_LABEL(view->master_value), text);
    }
    if (view->volume_master_scale &&
        (GtkWidget *)view->volume_master_scale != gtk_widget_get_toplevel(widget)) {
        gtk_range_set_value(GTK_RANGE(view->volume_master_scale), master);
    }
    boardGoSaveSettings(view->handle, global_on ? 1 : 0,
        (char *)(backend_id ? backend_id : "auto"),
        (char *)(sort_id ? sort_id : "manual"), master,
        (char *)(playback_id ? playback_id : "interrupt"),
        (char *)(stop_hotkey ? stop_hotkey : ""), limiter ? 1 : 0, max_sounds);
}

static gboolean settings_switch_state(GtkSwitch *sw, gboolean state, gpointer data) {
    gtk_switch_set_state(sw, state);
    settings_changed(GTK_WIDGET(sw), data);
    return TRUE;
}

static void click_open_assets(GtkButton *btn, gpointer data) {
    (void)btn;
    BoardView *view = data;
    boardGoAction(view->handle, BOARD_OPEN_ASSETS, 0);
}

static void settings_destroyed(GtkWidget *dialog, gpointer data) {
    (void)dialog;
    BoardView *view = data;
    view->settings_dialog = NULL;
    view->settings_status_label = NULL;
    view->settings_diag_label = NULL;
    view->playback_combo = NULL;
    view->stop_hotkey_entry = NULL;
    view->limiter_switch = NULL;
    view->max_sounds_scale = NULL;
    view->max_sounds_value = NULL;
}

static void open_settings(GtkButton *button, gpointer data) {
    (void)button;
    BoardView *view = data;
    if (view->settings_dialog) {
        gtk_window_present(GTK_WINDOW(view->settings_dialog));
        return;
    }
    GtkWidget *dialog = gtk_dialog_new_with_buttons("Ajustes", GTK_WINDOW(view->window),
        GTK_DIALOG_DESTROY_WITH_PARENT, "Cerrar", GTK_RESPONSE_CLOSE, NULL);
    gtk_window_set_default_size(GTK_WINDOW(dialog), 520, 460);
    gtk_style_context_add_class(gtk_widget_get_style_context(dialog), "settings-dialog");

    GtkWidget *content = gtk_dialog_get_content_area(GTK_DIALOG(dialog));
    gtk_container_set_border_width(GTK_CONTAINER(content), 18);
    GtkWidget *notebook = gtk_notebook_new();
    gtk_box_pack_start(GTK_BOX(content), notebook, TRUE, TRUE, 0);
    GtkWidget *general_page = gtk_box_new(GTK_ORIENTATION_VERTICAL, 12);
    GtkWidget *playback_page = gtk_box_new(GTK_ORIENTATION_VERTICAL, 12);
    GtkWidget *output_page = gtk_box_new(GTK_ORIENTATION_VERTICAL, 12);
    GtkWidget *hotkeys_page = gtk_box_new(GTK_ORIENTATION_VERTICAL, 12);
    GtkWidget *appearance_page = gtk_box_new(GTK_ORIENTATION_VERTICAL, 12);
    GtkWidget *pages[] = {general_page, playback_page, output_page, hotkeys_page, appearance_page};
    const char *page_names[] = {"General", "Playback", "Audio output", "Hotkeys", "Appearance"};
    for (size_t i = 0; i < G_N_ELEMENTS(pages); i++) {
        gtk_container_set_border_width(GTK_CONTAINER(pages[i]), 12);
        gtk_notebook_append_page(GTK_NOTEBOOK(notebook), pages[i], gtk_label_new(page_names[i]));
    }
    GtkWidget *appearance_title = gtk_label_new("Theme");
    gtk_label_set_xalign(GTK_LABEL(appearance_title), 0);
    GtkWidget *theme = gtk_combo_box_text_new();
    gtk_combo_box_text_append(GTK_COMBO_BOX_TEXT(theme), "dark", "Dark");
    gtk_combo_box_set_active_id(GTK_COMBO_BOX(theme), "dark");
    gtk_widget_set_sensitive(theme, FALSE);
    gtk_box_pack_start(GTK_BOX(appearance_page), appearance_title, FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(appearance_page), theme, FALSE, FALSE, 0);

    GtkWidget *play_title = gtk_label_new("Playback behavior");
    gtk_label_set_xalign(GTK_LABEL(play_title), 0);
    gtk_style_context_add_class(gtk_widget_get_style_context(play_title), "section-title");
    gtk_box_pack_start(GTK_BOX(playback_page), play_title, FALSE, FALSE, 0);
    GtkWidget *mode_row = gtk_box_new(GTK_ORIENTATION_HORIZONTAL, 10);
    GtkWidget *mode_label = gtk_label_new("When a sound is triggered while another is playing");
    gtk_label_set_xalign(GTK_LABEL(mode_label), 0);
    gtk_widget_set_hexpand(mode_label, TRUE);
    GtkWidget *mode_combo = gtk_combo_box_text_new();
    gtk_combo_box_text_append(GTK_COMBO_BOX_TEXT(mode_combo), "overlap", "Overlap");
    gtk_combo_box_text_append(GTK_COMBO_BOX_TEXT(mode_combo), "interrupt", "Interrupt");
    gtk_combo_box_text_append(GTK_COMBO_BOX_TEXT(mode_combo), "ignore", "Ignore");
    gtk_combo_box_text_append(GTK_COMBO_BOX_TEXT(mode_combo), "queue", "Queue");
    gtk_combo_box_set_active_id(GTK_COMBO_BOX(mode_combo), view->playback_mode ? view->playback_mode : "interrupt");
    gtk_box_pack_start(GTK_BOX(mode_row), mode_label, TRUE, TRUE, 0);
    gtk_box_pack_start(GTK_BOX(mode_row), mode_combo, FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(playback_page), mode_row, FALSE, FALSE, 0);
    view->playback_combo = mode_combo;
    g_signal_connect(mode_combo, "changed", G_CALLBACK(settings_changed), view);

    GtkWidget *out_row = gtk_box_new(GTK_ORIENTATION_HORIZONTAL, 10);
    GtkWidget *out_label = gtk_label_new("Output device");
    gtk_label_set_xalign(GTK_LABEL(out_label), 0);
    GtkWidget *out_combo = gtk_combo_box_text_new();
    gtk_combo_box_text_append(GTK_COMBO_BOX_TEXT(out_combo), "default", "Default system device");
    gtk_combo_box_set_active_id(GTK_COMBO_BOX(out_combo), "default");
    gtk_widget_set_sensitive(out_combo, FALSE);
    gtk_box_pack_start(GTK_BOX(out_row), out_label, TRUE, TRUE, 0);
    gtk_box_pack_start(GTK_BOX(out_row), out_combo, FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(output_page), out_row, FALSE, FALSE, 0);

    GtkWidget *limiter_row = gtk_box_new(GTK_ORIENTATION_HORIZONTAL, 10);
    GtkWidget *limiter_text = gtk_box_new(GTK_ORIENTATION_VERTICAL, 2);
    GtkWidget *limiter_title = gtk_label_new("Limiter");
    gtk_label_set_xalign(GTK_LABEL(limiter_title), 0);
    GtkWidget *limiter_help = gtk_label_new("Prevents clipping when sounds overlap.");
    gtk_label_set_xalign(GTK_LABEL(limiter_help), 0);
    gtk_style_context_add_class(gtk_widget_get_style_context(limiter_help), "muted");
    GtkWidget *limiter = gtk_switch_new();
    gtk_switch_set_active(GTK_SWITCH(limiter), view->limiter);
    gtk_box_pack_start(GTK_BOX(limiter_text), limiter_title, FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(limiter_text), limiter_help, FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(limiter_row), limiter_text, TRUE, TRUE, 0);
    gtk_box_pack_start(GTK_BOX(limiter_row), limiter, FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(playback_page), limiter_row, FALSE, FALSE, 0);
    view->limiter_switch = limiter;
    g_object_set_data(G_OBJECT(dialog), "limiter-switch", limiter);
    g_signal_connect(limiter, "state-set", G_CALLBACK(settings_switch_state), view);

    GtkWidget *max_row = gtk_box_new(GTK_ORIENTATION_HORIZONTAL, 8);
    GtkWidget *max_text = gtk_box_new(GTK_ORIENTATION_VERTICAL, 2);
    GtkWidget *max_title = gtk_label_new("Max simultaneous sounds");
    gtk_label_set_xalign(GTK_LABEL(max_title), 0);
    GtkWidget *max_help = gtk_label_new("Keeps CPU usage low during games.");
    gtk_label_set_xalign(GTK_LABEL(max_help), 0);
    gtk_style_context_add_class(gtk_widget_get_style_context(max_help), "muted");
    GtkWidget *max_scale = gtk_scale_new_with_range(GTK_ORIENTATION_HORIZONTAL, 1, 32, 1);
    gtk_range_set_value(GTK_RANGE(max_scale), view->max_sounds);
    gtk_scale_set_draw_value(GTK_SCALE(max_scale), FALSE);
    gtk_widget_set_size_request(max_scale, 150, -1);
    char *max_value_text = g_strdup_printf("%d", view->max_sounds);
    view->max_sounds_value = gtk_label_new(max_value_text);
    g_free(max_value_text);
    gtk_box_pack_start(GTK_BOX(max_text), max_title, FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(max_text), max_help, FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(max_row), max_text, TRUE, TRUE, 0);
    gtk_box_pack_start(GTK_BOX(max_row), max_scale, FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(max_row), view->max_sounds_value, FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(playback_page), max_row, FALSE, FALSE, 0);
    view->max_sounds_scale = max_scale;
    g_signal_connect(max_scale, "value-changed", G_CALLBACK(settings_changed), view);

    GtkWidget *hotkey_row = gtk_box_new(GTK_ORIENTATION_HORIZONTAL, 10);
    GtkWidget *hotkey_label = gtk_label_new("Stop all sounds hotkey");
    gtk_label_set_xalign(GTK_LABEL(hotkey_label), 0);
    GtkWidget *hotkey_entry = gtk_entry_new();
    gtk_entry_set_placeholder_text(GTK_ENTRY(hotkey_entry), "e.g. Ctrl+Shift+Space");
    gtk_entry_set_text(GTK_ENTRY(hotkey_entry), view->stop_hotkey ? view->stop_hotkey : "");
    gtk_box_pack_start(GTK_BOX(hotkey_row), hotkey_label, TRUE, TRUE, 0);
    gtk_box_pack_start(GTK_BOX(hotkey_row), hotkey_entry, FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(hotkeys_page), hotkey_row, FALSE, FALSE, 0);
    view->stop_hotkey_entry = hotkey_entry;
    g_signal_connect(hotkey_entry, "changed", G_CALLBACK(settings_changed), view);

    /* Hotkeys globales */
    GtkWidget *hk_title = gtk_label_new("Atajos globales (minimizado / segundo plano)");
    gtk_label_set_xalign(GTK_LABEL(hk_title), 0);
    gtk_style_context_add_class(gtk_widget_get_style_context(hk_title), "section-title");
    gtk_box_pack_start(GTK_BOX(hotkeys_page), hk_title, FALSE, FALSE, 0);

    GtkWidget *sw_row = gtk_box_new(GTK_ORIENTATION_HORIZONTAL, 10);
    GtkWidget *sw_lbl = gtk_label_new("Escuchar teclas con la ventana minimizada");
    gtk_label_set_xalign(GTK_LABEL(sw_lbl), 0);
    GtkWidget *sw = gtk_switch_new();
    gtk_switch_set_active(GTK_SWITCH(sw), view->global_enabled);
    gtk_box_pack_start(GTK_BOX(sw_row), sw_lbl, TRUE, TRUE, 0);
    gtk_box_pack_start(GTK_BOX(sw_row), sw, FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(hotkeys_page), sw_row, FALSE, FALSE, 0);

    GtkWidget *be_row = gtk_box_new(GTK_ORIENTATION_HORIZONTAL, 10);
    GtkWidget *be_lbl = gtk_label_new("Backend de entrada");
    gtk_label_set_xalign(GTK_LABEL(be_lbl), 0);
    GtkWidget *be_combo = gtk_combo_box_text_new();
    gtk_combo_box_text_append(GTK_COMBO_BOX_TEXT(be_combo), "auto", "Automático (recomendado)");
    gtk_combo_box_text_append(GTK_COMBO_BOX_TEXT(be_combo), "portal", "Wayland — Global Shortcuts Portal");
    gtk_combo_box_text_append(GTK_COMBO_BOX_TEXT(be_combo), "xinput2", "X11 — XInput2 (sin robar tecla)");
    gtk_combo_box_text_append(GTK_COMBO_BOX_TEXT(be_combo), "evdev", "Direct input — evdev (/dev/input)");
    gtk_combo_box_set_active_id(GTK_COMBO_BOX(be_combo), view->backend_mode ? view->backend_mode : "auto");
    gtk_box_pack_start(GTK_BOX(be_row), be_lbl, TRUE, TRUE, 0);
    gtk_box_pack_start(GTK_BOX(be_row), be_combo, FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(hotkeys_page), be_row, FALSE, FALSE, 0);

    GtkWidget *st_lbl = gtk_label_new(view->backend_status ? view->backend_status : "Inactivo");
    gtk_label_set_xalign(GTK_LABEL(st_lbl), 0);
    gtk_label_set_line_wrap(GTK_LABEL(st_lbl), TRUE);
    gtk_style_context_add_class(gtk_widget_get_style_context(st_lbl), "muted");
    gtk_box_pack_start(GTK_BOX(hotkeys_page), st_lbl, FALSE, FALSE, 0);

    GtkWidget *diag_row = gtk_box_new(GTK_ORIENTATION_HORIZONTAL, 10);
    GtkWidget *diag_title = gtk_label_new("Última tecla global detectada:");
    gtk_label_set_xalign(GTK_LABEL(diag_title), 0);
    GtkWidget *diag_val = gtk_label_new((view->last_key && *view->last_key) ? view->last_key : "—");
    gtk_style_context_add_class(gtk_widget_get_style_context(diag_val), "diag-key");
    gtk_box_pack_start(GTK_BOX(diag_row), diag_title, TRUE, TRUE, 0);
    gtk_box_pack_start(GTK_BOX(diag_row), diag_val, FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(hotkeys_page), diag_row, FALSE, FALSE, 0);

    /* Orden */
    GtkWidget *ord_title = gtk_label_new("Orden de los sonidos");
    gtk_label_set_xalign(GTK_LABEL(ord_title), 0);
    gtk_style_context_add_class(gtk_widget_get_style_context(ord_title), "section-title");
    gtk_box_pack_start(GTK_BOX(general_page), ord_title, FALSE, FALSE, 0);

    GtkWidget *ord_row = gtk_box_new(GTK_ORIENTATION_HORIZONTAL, 10);
    GtkWidget *ord_lbl = gtk_label_new("Criterio (o usá ← / → en cada tarjeta)");
    gtk_label_set_xalign(GTK_LABEL(ord_lbl), 0);
    GtkWidget *ord_combo = gtk_combo_box_text_new();
    gtk_combo_box_text_append(GTK_COMBO_BOX_TEXT(ord_combo), "manual", "Manual");
    gtk_combo_box_text_append(GTK_COMBO_BOX_TEXT(ord_combo), "name", "Nombre (A–Z)");
    gtk_combo_box_text_append(GTK_COMBO_BOX_TEXT(ord_combo), "recent", "Más recientes primero");
    gtk_combo_box_text_append(GTK_COMBO_BOX_TEXT(ord_combo), "oldest", "Más antiguos primero");
    gtk_combo_box_set_active_id(GTK_COMBO_BOX(ord_combo), view->sort_mode ? view->sort_mode : "manual");
    gtk_box_pack_start(GTK_BOX(ord_row), ord_lbl, TRUE, TRUE, 0);
    gtk_box_pack_start(GTK_BOX(ord_row), ord_combo, FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(general_page), ord_row, FALSE, FALSE, 0);

    /* Assets */
    GtkWidget *as_title = gtk_label_new("Carpeta de audios (copia interna)");
    gtk_label_set_xalign(GTK_LABEL(as_title), 0);
    gtk_style_context_add_class(gtk_widget_get_style_context(as_title), "section-title");
    gtk_box_pack_start(GTK_BOX(general_page), as_title, FALSE, FALSE, 0);

    GtkWidget *as_row = gtk_box_new(GTK_ORIENTATION_HORIZONTAL, 10);
    GtkWidget *as_path = gtk_label_new(view->assets_dir ? view->assets_dir : "");
    gtk_label_set_xalign(GTK_LABEL(as_path), 0);
    gtk_label_set_ellipsize(GTK_LABEL(as_path), PANGO_ELLIPSIZE_MIDDLE);
    gtk_label_set_selectable(GTK_LABEL(as_path), TRUE);
    gtk_style_context_add_class(gtk_widget_get_style_context(as_path), "muted");
    GtkWidget *as_btn = gtk_button_new_with_label("Abrir carpeta");
    g_signal_connect(as_btn, "clicked", G_CALLBACK(click_open_assets), view);
    gtk_box_pack_start(GTK_BOX(as_row), as_path, TRUE, TRUE, 0);
    gtk_box_pack_start(GTK_BOX(as_row), as_btn, FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(general_page), as_row, FALSE, FALSE, 0);

    /* Acerca de / versión */
    GtkWidget *about_row = gtk_box_new(GTK_ORIENTATION_HORIZONTAL, 10);
    char *ver_text = g_strdup_printf("Versión instalada: v%s", view->app_version ? view->app_version : "dev");
    GtkWidget *ver_lbl = gtk_label_new(ver_text);
    g_free(ver_text);
    gtk_label_set_xalign(GTK_LABEL(ver_lbl), 0);
    gtk_style_context_add_class(gtk_widget_get_style_context(ver_lbl), "muted");
    GtkWidget *gh_link = gtk_link_button_new_with_label(
        view->repo_url ? view->repo_url : "https://github.com/tomihq/live-engine-soundboard",
        "GitHub (@tomihq)");
    gtk_box_pack_start(GTK_BOX(about_row), ver_lbl, TRUE, TRUE, 0);
    gtk_box_pack_start(GTK_BOX(about_row), gh_link, FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(general_page), about_row, FALSE, FALSE, 0);

    view->settings_dialog = dialog;
    view->settings_status_label = st_lbl;
    view->settings_diag_label = diag_val;
    g_object_set_data(G_OBJECT(dialog), "global-switch", sw);
    g_object_set_data(G_OBJECT(dialog), "backend-combo", be_combo);
    g_object_set_data(G_OBJECT(dialog), "sort-combo", ord_combo);

    g_signal_connect(sw, "state-set", G_CALLBACK(settings_switch_state), view);
    g_signal_connect(be_combo, "changed", G_CALLBACK(settings_changed), view);
    g_signal_connect(ord_combo, "changed", G_CALLBACK(settings_changed), view);
    g_signal_connect(dialog, "response", G_CALLBACK(gtk_widget_destroy), NULL);
    g_signal_connect(dialog, "destroy", G_CALLBACK(settings_destroyed), view);
    gtk_widget_show_all(dialog);
}

int board_init(const char *css) {
    if (!gtk_init_check(NULL, NULL)) {
        return 0;
    }
    g_set_application_name("Pulse Soundboard");
    g_object_set(gtk_settings_get_default(), "gtk-application-prefer-dark-theme", TRUE, NULL);
    GtkCssProvider *provider = gtk_css_provider_new();
    gtk_css_provider_load_from_data(provider, css, -1, NULL);
    gtk_style_context_add_provider_for_screen(gdk_screen_get_default(), GTK_STYLE_PROVIDER(provider),
        GTK_STYLE_PROVIDER_PRIORITY_APPLICATION);
    g_object_unref(provider);
    return 1;
}

void board_start_error(const char *message) {
    GtkWidget *dialog = gtk_message_dialog_new(NULL, GTK_DIALOG_MODAL, GTK_MESSAGE_ERROR,
        GTK_BUTTONS_CLOSE, "Pulse Soundboard");
    gtk_message_dialog_format_secondary_text(GTK_MESSAGE_DIALOG(dialog), "%s", message);
    gtk_dialog_run(GTK_DIALOG(dialog));
    gtk_widget_destroy(dialog);
}

BoardView *board_new(uintptr_t handle) {
    int wake = eventfd(0, EFD_NONBLOCK | EFD_CLOEXEC);
    if (wake == -1) {
        return NULL;
    }
    BoardView *view = g_new0(BoardView, 1);
    view->handle = handle;
    view->wake = wake;
    view->global_enabled = TRUE;
    view->window = gtk_window_new(GTK_WINDOW_TOPLEVEL);
    gtk_window_set_title(GTK_WINDOW(view->window), "Pulse Soundboard");
    gtk_window_set_default_size(GTK_WINDOW(view->window), 1040, 680);
    gtk_widget_set_size_request(view->window, 400, 320);
    gtk_window_set_icon_name(GTK_WINDOW(view->window), "audio-x-generic");
    gtk_style_context_add_class(gtk_widget_get_style_context(view->window), "soundboard");

    GtkWidget *header = gtk_header_bar_new();
    gtk_header_bar_set_title(GTK_HEADER_BAR(header), "Pulse Soundboard");
    gtk_header_bar_set_show_close_button(GTK_HEADER_BAR(header), TRUE);
    GtkWidget *settings_btn = gtk_button_new_with_label("⚙ Ajustes");
    g_signal_connect(settings_btn, "clicked", G_CALLBACK(open_settings), view);
    gtk_header_bar_pack_end(GTK_HEADER_BAR(header), settings_btn);
    gtk_window_set_titlebar(GTK_WINDOW(view->window), header);
    gtk_widget_show_all(header);

    g_signal_connect(view->window, "delete-event", G_CALLBACK(close_window), view);
    g_signal_connect(view->window, "key-press-event", G_CALLBACK(key_pressed), view);

    GtkWidget *root = gtk_box_new(GTK_ORIENTATION_VERTICAL, 14);
    gtk_container_set_border_width(GTK_CONTAINER(root), 18);
    GtkWidget *toolbar = gtk_box_new(GTK_ORIENTATION_HORIZONTAL, 10);
    GtkWidget *master_box = gtk_box_new(GTK_ORIENTATION_VERTICAL, 2);
    GtkWidget *master_head = gtk_box_new(GTK_ORIENTATION_HORIZONTAL, 6);
    GtkWidget *master_label = gtk_label_new("Master volume");
    view->master_value = gtk_label_new("100%");
    gtk_style_context_add_class(gtk_widget_get_style_context(view->master_value), "accent");
    gtk_box_pack_start(GTK_BOX(master_head), master_label, TRUE, TRUE, 0);
    gtk_box_pack_start(GTK_BOX(master_head), view->master_value, FALSE, FALSE, 0);
    view->master_scale = gtk_scale_new_with_range(GTK_ORIENTATION_HORIZONTAL, 0, 100, 1);
    gtk_widget_set_size_request(view->master_scale, 190, -1);
    gtk_scale_set_draw_value(GTK_SCALE(view->master_scale), FALSE);
    gtk_range_set_value(GTK_RANGE(view->master_scale), 100);
    gtk_box_pack_start(GTK_BOX(master_box), master_head, FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(master_box), view->master_scale, FALSE, FALSE, 0);
    g_signal_connect(view->master_scale, "value-changed", G_CALLBACK(master_volume_changed), view);
    GtkWidget *add = gtk_button_new_with_label("Importar audio…");
    gtk_style_context_add_class(gtk_widget_get_style_context(add), "primary");
    view->stop = gtk_button_new_with_label("Detener");
    view->pause = gtk_button_new_with_label("Pause");
    gtk_widget_set_sensitive(view->pause, FALSE);
    gtk_widget_set_sensitive(view->stop, FALSE);
    g_signal_connect(add, "clicked", G_CALLBACK(open_import), view);
    g_signal_connect(view->pause, "clicked", G_CALLBACK(click_pause), view);
    g_signal_connect(view->stop, "clicked", G_CALLBACK(click_stop), view);
    gtk_box_pack_start(GTK_BOX(toolbar), master_box, FALSE, FALSE, 0);
    view->search = gtk_search_entry_new();
    gtk_widget_set_size_request(view->search, 220, -1);
    gtk_entry_set_placeholder_text(GTK_ENTRY(view->search), "Search sounds");
    gtk_box_pack_start(GTK_BOX(toolbar), view->search, FALSE, FALSE, 0);
    GtkWidget *volume_btn = gtk_button_new_with_label("Volume");
    g_signal_connect(volume_btn, "clicked", G_CALLBACK(open_volume), view);
    gtk_box_pack_start(GTK_BOX(toolbar), volume_btn, FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(toolbar), gtk_box_new(GTK_ORIENTATION_HORIZONTAL, 0), TRUE, TRUE, 0);
    gtk_box_pack_start(GTK_BOX(toolbar), add, FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(toolbar), view->pause, FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(toolbar), view->stop, FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(root), toolbar, FALSE, FALSE, 0);

    view->stack = gtk_stack_new();
    GtkWidget *empty = gtk_label_new("Arrastrá archivos WAV, MP3 u OGG acá para crear slots.");
    gtk_label_set_line_wrap(GTK_LABEL(empty), TRUE);
    gtk_label_set_justify(GTK_LABEL(empty), GTK_JUSTIFY_CENTER);
    gtk_style_context_add_class(gtk_widget_get_style_context(empty), "empty");
    gtk_stack_add_named(GTK_STACK(view->stack), empty, "empty");

    view->scroll = gtk_scrolled_window_new(NULL, NULL);
    gtk_scrolled_window_set_policy(GTK_SCROLLED_WINDOW(view->scroll), GTK_POLICY_NEVER, GTK_POLICY_AUTOMATIC);
    view->slots = gtk_flow_box_new();
    gtk_flow_box_set_filter_func(GTK_FLOW_BOX(view->slots), filter_slot, view, NULL);
    gtk_flow_box_set_selection_mode(GTK_FLOW_BOX(view->slots), GTK_SELECTION_NONE);
    gtk_flow_box_set_homogeneous(GTK_FLOW_BOX(view->slots), TRUE);
    gtk_flow_box_set_column_spacing(GTK_FLOW_BOX(view->slots), 10);
    gtk_flow_box_set_row_spacing(GTK_FLOW_BOX(view->slots), 10);
    gtk_flow_box_set_max_children_per_line(GTK_FLOW_BOX(view->slots), 4);
    gtk_widget_set_valign(view->slots, GTK_ALIGN_START);
    gtk_container_add(GTK_CONTAINER(view->scroll), view->slots);
    g_signal_connect(view->search, "search-changed", G_CALLBACK(search_changed), view);
    gtk_stack_add_named(GTK_STACK(view->stack), view->scroll, "slots");

    /* Ghost slot at the end of the grid for drag & drop visual placement */
    GtkWidget *ghost = gtk_label_new("+ Soltá acá para agregar");
    gtk_widget_set_size_request(ghost, 165, -1);
    gtk_style_context_add_class(gtk_widget_get_style_context(ghost), "ghost-slot");
    gtk_widget_set_no_show_all(ghost, TRUE);
    gtk_flow_box_insert(GTK_FLOW_BOX(view->slots), ghost, -1);
    view->ghost_slot = gtk_widget_get_parent(ghost);
    gtk_widget_set_no_show_all(view->ghost_slot, TRUE);
    gtk_widget_hide(view->ghost_slot);
    gtk_widget_show(ghost);

    view->drop_zone = gtk_overlay_new();
    gtk_style_context_add_class(gtk_widget_get_style_context(view->drop_zone), "drop-zone");
    gtk_container_add(GTK_CONTAINER(view->drop_zone), view->stack);
    view->drop_hint = gtk_revealer_new();
    gtk_revealer_set_transition_type(GTK_REVEALER(view->drop_hint), GTK_REVEALER_TRANSITION_TYPE_CROSSFADE);
    gtk_revealer_set_transition_duration(GTK_REVEALER(view->drop_hint), 150);
    gtk_widget_set_halign(view->drop_hint, GTK_ALIGN_CENTER);
    gtk_widget_set_valign(view->drop_hint, GTK_ALIGN_CENTER);
    GtkWidget *hint = gtk_label_new("Soltá los audios para importar");
    gtk_style_context_add_class(gtk_widget_get_style_context(hint), "drop-hint");
    gtk_container_add(GTK_CONTAINER(view->drop_hint), hint);
    gtk_overlay_add_overlay(GTK_OVERLAY(view->drop_zone), view->drop_hint);
    gtk_overlay_set_overlay_pass_through(GTK_OVERLAY(view->drop_zone), view->drop_hint, TRUE);
    gtk_box_pack_start(GTK_BOX(root), view->drop_zone, TRUE, TRUE, 0);

    GtkTargetEntry target = {"text/uri-list", 0, 0};
    gtk_drag_dest_set(view->window, 0, &target, 1, GDK_ACTION_COPY | GDK_ACTION_MOVE | GDK_ACTION_LINK);
    g_signal_connect(view->window, "drag-motion", G_CALLBACK(drag_motion), view);
    g_signal_connect(view->window, "drag-leave", G_CALLBACK(drag_leave), view);
    g_signal_connect(view->window, "drag-drop", G_CALLBACK(drag_drop), view);
    g_signal_connect(view->window, "drag-data-received", G_CALLBACK(receive_drop), view);

    GtkWidget *footer = gtk_box_new(GTK_ORIENTATION_HORIZONTAL, 8);
    view->status = gtk_label_new("Listo");
    gtk_label_set_xalign(GTK_LABEL(view->status), 0);
    gtk_label_set_ellipsize(GTK_LABEL(view->status), PANGO_ELLIPSIZE_END);
    view->version_label = gtk_label_new("vdev");
    gtk_style_context_add_class(gtk_widget_get_style_context(view->version_label), "footer-meta");
    view->repo_link = gtk_link_button_new_with_label(
        "https://github.com/tomihq/live-engine-soundboard", "GitHub");
    gtk_box_pack_start(GTK_BOX(footer), view->status, TRUE, TRUE, 0);
    gtk_box_pack_start(GTK_BOX(footer), view->version_label, FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(footer), view->repo_link, FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(root), footer, FALSE, FALSE, 0);
    gtk_container_add(GTK_CONTAINER(view->window), root);
    gtk_widget_show_all(root);
    view->wake_source = g_unix_fd_add(wake, G_IO_IN, dispatch_wake, view);
    return view;
}

void board_run(BoardView *view) {
    gtk_widget_show(view->window);
    gtk_main();
}

void board_quit(void) {
    if (gtk_main_level() != 0) {
        gtk_main_quit();
    }
}

void board_free(BoardView *view) {
    g_source_remove(view->wake_source);
    if (view->scroll_source != 0) {
        g_source_remove(view->scroll_source);
    }
    g_free(view->backend_mode);
    g_free(view->sort_mode);
    g_free(view->assets_dir);
    g_free(view->backend_status);
    g_free(view->last_key);
    g_free(view->playback_mode);
    g_free(view->stop_hotkey);
    g_free(view->app_version);
    g_free(view->repo_url);
    close(view->wake);
    gtk_widget_destroy(view->window);
    g_free(view);
}

void board_notify(BoardView *view) {
    uint64_t signal = 1;
    ssize_t result;
    do {
        result = write(view->wake, &signal, sizeof signal);
    } while (result == -1 && errno == EINTR);
}

void board_clear_slots(BoardView *view) {
    GList *children = gtk_container_get_children(GTK_CONTAINER(view->slots));
    for (GList *item = children; item != NULL; item = item->next) {
        GtkWidget *child = GTK_WIDGET(item->data);
        if (child != view->ghost_slot) {
            gtk_widget_destroy(child);
        }
    }
    g_list_free(children);
}

void board_add_slot(BoardView *view, int64_t id, const char *name, const char *shortcut_label,
    int clip_volume, int effective_volume) {
    GtkWidget *slot = gtk_box_new(GTK_ORIENTATION_VERTICAL, 8);
    gtk_widget_set_size_request(slot, 210, -1);
    gtk_style_context_add_class(gtk_widget_get_style_context(slot), "slot");
    g_object_set_data(G_OBJECT(slot), "sound-id", (gpointer)(intptr_t)id);

    GtkWidget *top = gtk_box_new(GTK_ORIENTATION_HORIZONTAL, 4);
    char *safe_name = g_utf8_make_valid(name, -1);
    g_object_set_data_full(G_OBJECT(slot), "sound-name", g_strdup(safe_name), g_free);
    g_object_set_data(G_OBJECT(slot), "clip-volume", (gpointer)(intptr_t)clip_volume);
    GtkWidget *title = gtk_label_new(safe_name);
    gtk_label_set_xalign(GTK_LABEL(title), 0);
    gtk_label_set_ellipsize(GTK_LABEL(title), PANGO_ELLIPSIZE_END);
    gtk_widget_set_tooltip_text(title, safe_name);
    gtk_style_context_add_class(gtk_widget_get_style_context(title), "slot-title");
    g_free(safe_name);

    GtkWidget *menu_btn = gtk_button_new_with_label("⋯");
    gtk_style_context_add_class(gtk_widget_get_style_context(menu_btn), "mini");
    g_object_set_data(G_OBJECT(menu_btn), "sound-id", (gpointer)(intptr_t)id);
    g_object_set_data(G_OBJECT(menu_btn), "slot-widget", slot);
    g_signal_connect(menu_btn, "clicked", G_CALLBACK(open_slot_menu), view);

    gtk_box_pack_start(GTK_BOX(top), title, TRUE, TRUE, 0);
    gtk_box_pack_start(GTK_BOX(top), menu_btn, FALSE, FALSE, 0);

    GtkWidget *play = gtk_button_new_with_label("Reproducir");
    g_object_set_data(G_OBJECT(play), "board-action", (gpointer)(intptr_t)BOARD_PLAY);
    g_object_set_data(G_OBJECT(play), "sound-id", (gpointer)(intptr_t)id);
    g_signal_connect(play, "clicked", G_CALLBACK(click_action), view);

    GtkWidget *edit = gtk_button_new_with_label("Edit sound");
    gtk_style_context_add_class(gtk_widget_get_style_context(edit), "mini");
    g_object_set_data(G_OBJECT(edit), "sound-id", (gpointer)(intptr_t)id);
    g_signal_connect(edit, "clicked", G_CALLBACK(click_edit), view);

    GtkWidget *key = gtk_button_new();
    g_object_set_data(G_OBJECT(key), "sound-id", (gpointer)(intptr_t)id);
    set_shortcut_label(key, shortcut_label);
    g_signal_connect(key, "clicked", G_CALLBACK(open_bind), view);
    g_object_set_data(G_OBJECT(slot), "edit-button", edit);
    g_object_set_data(G_OBJECT(slot), "key-button", key);

    gtk_box_pack_start(GTK_BOX(slot), top, FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(slot), play, FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(slot), edit, FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(slot), key, FALSE, FALSE, 0);
    char *volume_text = g_strdup_printf("Clip %d%%  ·  Effective %d%%", clip_volume, effective_volume);
    GtkWidget *volume_label = gtk_label_new(volume_text);
    g_free(volume_text);
    gtk_label_set_xalign(GTK_LABEL(volume_label), 0);
    gtk_style_context_add_class(gtk_widget_get_style_context(volume_label), "muted");
    gtk_box_pack_start(GTK_BOX(slot), volume_label, FALSE, FALSE, 0);

    /* Insert right before the trailing ghost_slot */
    GList *children = gtk_container_get_children(GTK_CONTAINER(view->slots));
    gint pos = (gint)g_list_length(children) - 1;
    g_list_free(children);
    if (pos < 0) pos = 0;
    gtk_flow_box_insert(GTK_FLOW_BOX(view->slots), slot, pos);
    gtk_widget_show_all(gtk_widget_get_parent(slot));
}

void board_show_slots(BoardView *view, int has_slots) {
    gtk_stack_set_visible_child_name(GTK_STACK(view->stack), has_slots ? "slots" : "empty");
}

static gboolean scroll_to_last(gpointer data) {
    BoardView *view = data;
    view->scroll_source = 0;
    GtkAdjustment *vertical = gtk_scrolled_window_get_vadjustment(GTK_SCROLLED_WINDOW(view->scroll));
    gtk_adjustment_set_value(vertical, gtk_adjustment_get_upper(vertical) - gtk_adjustment_get_page_size(vertical));
    return G_SOURCE_REMOVE;
}

void board_scroll_to_last(BoardView *view) {
    if (view->scroll_source == 0) {
        view->scroll_source = g_idle_add_full(G_PRIORITY_LOW, scroll_to_last, view, NULL);
    }
}

void board_status(BoardView *view, int64_t active, const char *message, int is_error) {
    char *safe_message = g_utf8_make_valid(message, -1);
    gtk_label_set_text(GTK_LABEL(view->status), safe_message);
    gtk_widget_set_tooltip_text(view->status, safe_message);
    g_free(safe_message);
    GtkStyleContext *style = gtk_widget_get_style_context(view->status);
    if (is_error) {
        gtk_style_context_add_class(style, "error");
    } else {
        gtk_style_context_remove_class(style, "error");
    }
    gtk_widget_set_sensitive(view->stop, active != 0);
    gtk_widget_set_sensitive(view->pause, active != 0);
    if (active == 0) {
        view->paused = FALSE;
        gtk_button_set_label(GTK_BUTTON(view->pause), "Pause");
    }
    GList *children = gtk_container_get_children(GTK_CONTAINER(view->slots));
    for (GList *item = children; item != NULL; item = item->next) {
        GtkWidget *fb_child = GTK_WIDGET(item->data);
        if (fb_child == view->ghost_slot) continue;
        GtkWidget *slot = gtk_bin_get_child(GTK_BIN(fb_child));
        int64_t id = (intptr_t)g_object_get_data(G_OBJECT(slot), "sound-id");
        GtkStyleContext *slot_style = gtk_widget_get_style_context(slot);
        if (id == active) {
            gtk_style_context_add_class(slot_style, "playing");
        } else {
            gtk_style_context_remove_class(slot_style, "playing");
        }
    }
    g_list_free(children);
}

void board_set_settings_state(BoardView *view, int global_enabled, const char *backend_mode,
    const char *sort_mode, const char *assets_dir, const char *backend_status,
    int master_volume, const char *playback_mode, const char *stop_hotkey,
    int limiter, int max_sounds) {
    view->global_enabled = global_enabled != 0;
    g_free(view->backend_mode);
    view->backend_mode = g_strdup(backend_mode ? backend_mode : "auto");
    g_free(view->sort_mode);
    view->sort_mode = g_strdup(sort_mode ? sort_mode : "manual");
    g_free(view->assets_dir);
    view->assets_dir = g_strdup(assets_dir ? assets_dir : "");
    g_free(view->backend_status);
    view->backend_status = g_strdup(backend_status ? backend_status : "");
    view->master_volume = master_volume;
    view->limiter = limiter != 0;
    view->max_sounds = max_sounds;
    g_free(view->playback_mode);
    view->playback_mode = g_strdup(playback_mode ? playback_mode : "interrupt");
    g_free(view->stop_hotkey);
    view->stop_hotkey = g_strdup(stop_hotkey ? stop_hotkey : "");
    if (view->master_scale) {
        gtk_range_set_value(GTK_RANGE(view->master_scale), view->master_volume);
    }
    if (view->master_value) {
        char text[16];
        g_snprintf(text, sizeof(text), "%d%%", view->master_volume);
        gtk_label_set_text(GTK_LABEL(view->master_value), text);
    }
    if (view->playback_combo) {
        gtk_combo_box_set_active_id(GTK_COMBO_BOX(view->playback_combo), view->playback_mode);
    }
    if (view->stop_hotkey_entry && !gtk_widget_has_focus(view->stop_hotkey_entry)) {
        gtk_entry_set_text(GTK_ENTRY(view->stop_hotkey_entry), view->stop_hotkey);
    }
    if (view->limiter_switch) {
        gtk_switch_set_active(GTK_SWITCH(view->limiter_switch), view->limiter);
    }
    if (view->max_sounds_scale) {
        gtk_range_set_value(GTK_RANGE(view->max_sounds_scale), view->max_sounds);
    }
    if (view->max_sounds_value) {
        char text[16];
        g_snprintf(text, sizeof(text), "%d", view->max_sounds);
        gtk_label_set_text(GTK_LABEL(view->max_sounds_value), text);
    }
    if (view->settings_status_label) {
        gtk_label_set_text(GTK_LABEL(view->settings_status_label), view->backend_status);
    }
}

void board_set_last_key(BoardView *view, const char *label) {
    g_free(view->last_key);
    view->last_key = g_strdup(label ? label : "");
    if (view->settings_diag_label) {
        gtk_label_set_text(GTK_LABEL(view->settings_diag_label), *view->last_key ? view->last_key : "—");
    }
}

void board_set_app_info(BoardView *view, const char *version, const char *repo_url) {
    g_free(view->app_version);
    view->app_version = g_strdup(version ? version : "dev");
    g_free(view->repo_url);
    view->repo_url = g_strdup(repo_url ? repo_url : "");
    if (view->version_label) {
        char *txt = g_strdup_printf("v%s", view->app_version);
        gtk_label_set_text(GTK_LABEL(view->version_label), txt);
        g_free(txt);
    }
    if (view->repo_link && *view->repo_url) {
        gtk_link_button_set_uri(GTK_LINK_BUTTON(view->repo_link), view->repo_url);
    }
}

void board_set_icon(BoardView *view, const void *png_data, int png_len) {
    if (!view || !png_data || png_len <= 0) return;
    GdkPixbufLoader *loader = gdk_pixbuf_loader_new();
    if (gdk_pixbuf_loader_write(loader, (const guchar *)png_data, (gsize)png_len, NULL)) {
        gdk_pixbuf_loader_close(loader, NULL);
        GdkPixbuf *pix = gdk_pixbuf_loader_get_pixbuf(loader);
        if (pix) {
            gtk_window_set_icon(GTK_WINDOW(view->window), pix);
        }
    }
    g_object_unref(loader);
}
