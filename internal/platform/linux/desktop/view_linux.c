#include <errno.h>
#include <gtk/gtk.h>
#include <glib-unix.h>
#include <stdint.h>
#include <sys/eventfd.h>
#include <unistd.h>
#include "view.h"
#include "_cgo_export.h"

struct BoardView {
    uintptr_t handle;
    GtkWidget *window;
    GtkWidget *stack;
    GtkWidget *slots;
    GtkWidget *stop;
    GtkWidget *status;
    int wake;
    guint wake_source;
};

static gboolean close_window(GtkWidget *window, GdkEvent *event, gpointer data) {
    board_quit();
    return TRUE;
}

static gboolean key_pressed(GtkWidget *window, GdkEventKey *event, gpointer data) {
    BoardView *view = data;
    if (event->state & (GDK_CONTROL_MASK | GDK_MOD1_MASK | GDK_SUPER_MASK | GDK_META_MASK)) {
        return FALSE;
    }
    gunichar key = g_unichar_tolower(gdk_keyval_to_unicode(event->keyval));
    if ((key >= 'a' && key <= 'z') || (key >= '0' && key <= '9')) {
        return boardGoKey(view->handle, key);
    }
    return FALSE;
}

static gboolean dispatch_wake(gint fd, GIOCondition condition, gpointer data) {
    BoardView *view = data;
    uint64_t pending;
    if (read(fd, &pending, sizeof pending) == sizeof pending) {
        boardGoWake(view->handle);
    }
    return G_SOURCE_CONTINUE;
}

static void import_response(GtkDialog *dialog, gint response, gpointer data) {
    BoardView *view = data;
    char *path = NULL;
    if (response == GTK_RESPONSE_ACCEPT) {
        path = gtk_file_chooser_get_filename(GTK_FILE_CHOOSER(dialog));
    }
    gtk_widget_destroy(GTK_WIDGET(dialog));
    if (path != NULL) {
        boardGoAction(view->handle, BOARD_IMPORT, 0, path);
        g_free(path);
    }
}

static void open_import(GtkButton *button, gpointer data) {
    BoardView *view = data;
    GtkWidget *dialog = gtk_file_chooser_dialog_new("Importar audio", GTK_WINDOW(view->window),
        GTK_FILE_CHOOSER_ACTION_OPEN, "Cancelar", GTK_RESPONSE_CANCEL,
        "Importar", GTK_RESPONSE_ACCEPT, NULL);
    gtk_window_set_modal(GTK_WINDOW(dialog), TRUE);
    gtk_window_set_destroy_with_parent(GTK_WINDOW(dialog), TRUE);
    gtk_file_chooser_set_local_only(GTK_FILE_CHOOSER(dialog), TRUE);
    GtkFileFilter *filter = gtk_file_filter_new();
    gtk_file_filter_set_name(filter, "Audio WAV, MP3 y OGG");
    gtk_file_filter_add_pattern(filter, "*.[Ww][Aa][Vv]");
    gtk_file_filter_add_pattern(filter, "*.[Mm][Pp]3");
    gtk_file_filter_add_pattern(filter, "*.[Oo][Gg][Gg]");
    gtk_file_chooser_add_filter(GTK_FILE_CHOOSER(dialog), filter);
    g_signal_connect(dialog, "response", G_CALLBACK(import_response), view);
    gtk_widget_show_all(dialog);
}

static void bind_response(GtkDialog *dialog, gint response, gpointer data) {
    BoardView *view = data;
    int64_t id = (intptr_t)g_object_get_data(G_OBJECT(dialog), "sound-id");
    GtkWidget *entry = g_object_get_data(G_OBJECT(dialog), "key-entry");
    char *key = response == GTK_RESPONSE_ACCEPT ? g_strdup(gtk_entry_get_text(GTK_ENTRY(entry))) : NULL;
    gtk_widget_destroy(GTK_WIDGET(dialog));
    if (key != NULL) {
        boardGoAction(view->handle, BOARD_BIND, id, key);
        g_free(key);
    }
}

static void open_bind(GtkButton *button, gpointer data) {
    BoardView *view = data;
    GtkWidget *dialog = gtk_dialog_new_with_buttons("Asignar tecla", GTK_WINDOW(view->window),
        GTK_DIALOG_MODAL | GTK_DIALOG_DESTROY_WITH_PARENT,
        "Cancelar", GTK_RESPONSE_CANCEL, "Guardar", GTK_RESPONSE_ACCEPT, NULL);
    GtkWidget *content = gtk_dialog_get_content_area(GTK_DIALOG(dialog));
    gtk_container_set_border_width(GTK_CONTAINER(content), 16);
    gtk_box_set_spacing(GTK_BOX(content), 10);
    GtkWidget *label = gtk_label_new("Una letra o número. Dejá el campo vacío para quitar la tecla.");
    GtkWidget *entry = gtk_entry_new();
    gtk_entry_set_max_length(GTK_ENTRY(entry), 1);
    gtk_entry_set_activates_default(GTK_ENTRY(entry), TRUE);
    gtk_entry_set_text(GTK_ENTRY(entry), g_object_get_data(G_OBJECT(button), "shortcut"));
    gtk_label_set_xalign(GTK_LABEL(label), 0);
    gtk_box_pack_start(GTK_BOX(content), label, FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(content), entry, FALSE, FALSE, 0);
    gtk_dialog_set_default_response(GTK_DIALOG(dialog), GTK_RESPONSE_ACCEPT);
    g_object_set_data(G_OBJECT(dialog), "sound-id", g_object_get_data(G_OBJECT(button), "sound-id"));
    g_object_set_data(G_OBJECT(dialog), "key-entry", entry);
    g_signal_connect(dialog, "response", G_CALLBACK(bind_response), view);
    gtk_widget_show_all(dialog);
    gtk_widget_grab_focus(entry);
}

static void click_play(GtkButton *button, gpointer data) {
    BoardView *view = data;
    int64_t id = (intptr_t)g_object_get_data(G_OBJECT(button), "sound-id");
    boardGoAction(view->handle, BOARD_PLAY, id, NULL);
}

static void click_stop(GtkButton *button, gpointer data) {
    BoardView *view = data;
    boardGoAction(view->handle, BOARD_STOP, 0, NULL);
}

int board_init(const char *css) {
    if (!gtk_init_check(NULL, NULL)) {
        return 0;
    }
    g_set_application_name("Live Engine Soundboard");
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
        GTK_BUTTONS_CLOSE, "Live Engine Soundboard");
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
    view->window = gtk_window_new(GTK_WINDOW_TOPLEVEL);
    gtk_window_set_title(GTK_WINDOW(view->window), "Live Engine Soundboard");
    gtk_window_set_default_size(GTK_WINDOW(view->window), 840, 500);
    gtk_widget_set_size_request(view->window, 390, 300);
    gtk_window_set_icon_name(GTK_WINDOW(view->window), "audio-x-generic");
    gtk_style_context_add_class(gtk_widget_get_style_context(view->window), "soundboard");
    GtkWidget *header = gtk_header_bar_new();
    gtk_header_bar_set_title(GTK_HEADER_BAR(header), "Live Engine Soundboard");
    gtk_header_bar_set_show_close_button(GTK_HEADER_BAR(header), TRUE);
    gtk_window_set_titlebar(GTK_WINDOW(view->window), header);
    gtk_widget_show(header);
    g_signal_connect(view->window, "delete-event", G_CALLBACK(close_window), view);
    g_signal_connect(view->window, "key-press-event", G_CALLBACK(key_pressed), view);

    GtkWidget *root = gtk_box_new(GTK_ORIENTATION_VERTICAL, 14);
    gtk_container_set_border_width(GTK_CONTAINER(root), 18);
    GtkWidget *toolbar = gtk_box_new(GTK_ORIENTATION_HORIZONTAL, 8);
    GtkWidget *add = gtk_button_new_with_label("Importar audio…");
    gtk_style_context_add_class(gtk_widget_get_style_context(add), "primary");
    view->stop = gtk_button_new_with_label("Detener");
    gtk_widget_set_sensitive(view->stop, FALSE);
    g_signal_connect(add, "clicked", G_CALLBACK(open_import), view);
    g_signal_connect(view->stop, "clicked", G_CALLBACK(click_stop), view);
    gtk_box_pack_start(GTK_BOX(toolbar), add, FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(toolbar), view->stop, FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(root), toolbar, FALSE, FALSE, 0);

    view->stack = gtk_stack_new();
    GtkWidget *empty = gtk_label_new("Importá un audio WAV, MP3 u OGG para crear el primer slot.");
    gtk_label_set_line_wrap(GTK_LABEL(empty), TRUE);
    gtk_label_set_justify(GTK_LABEL(empty), GTK_JUSTIFY_CENTER);
    gtk_style_context_add_class(gtk_widget_get_style_context(empty), "empty");
    gtk_stack_add_named(GTK_STACK(view->stack), empty, "empty");

    GtkWidget *scroll = gtk_scrolled_window_new(NULL, NULL);
    gtk_scrolled_window_set_policy(GTK_SCROLLED_WINDOW(scroll), GTK_POLICY_NEVER, GTK_POLICY_AUTOMATIC);
    view->slots = gtk_flow_box_new();
    gtk_flow_box_set_selection_mode(GTK_FLOW_BOX(view->slots), GTK_SELECTION_NONE);
    gtk_flow_box_set_homogeneous(GTK_FLOW_BOX(view->slots), TRUE);
    gtk_flow_box_set_column_spacing(GTK_FLOW_BOX(view->slots), 10);
    gtk_flow_box_set_row_spacing(GTK_FLOW_BOX(view->slots), 10);
    gtk_flow_box_set_max_children_per_line(GTK_FLOW_BOX(view->slots), 4);
    gtk_widget_set_valign(view->slots, GTK_ALIGN_START);
    gtk_container_add(GTK_CONTAINER(scroll), view->slots);
    gtk_stack_add_named(GTK_STACK(view->stack), scroll, "slots");
    gtk_box_pack_start(GTK_BOX(root), view->stack, TRUE, TRUE, 0);

    view->status = gtk_label_new("Listo");
    gtk_label_set_xalign(GTK_LABEL(view->status), 0);
    gtk_label_set_ellipsize(GTK_LABEL(view->status), PANGO_ELLIPSIZE_END);
    gtk_box_pack_start(GTK_BOX(root), view->status, FALSE, FALSE, 0);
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
    close(view->wake);
    gtk_widget_destroy(view->window);
    g_free(view);
}

// Background Go goroutines only signal the eventfd. GTK stays on its main thread.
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
        gtk_widget_destroy(item->data);
    }
    g_list_free(children);
}

void board_add_slot(BoardView *view, int64_t id, const char *name, const char *shortcut) {
    GtkWidget *slot = gtk_box_new(GTK_ORIENTATION_VERTICAL, 10);
    gtk_widget_set_size_request(slot, 165, -1);
    gtk_style_context_add_class(gtk_widget_get_style_context(slot), "slot");
    g_object_set_data(G_OBJECT(slot), "sound-id", (gpointer)(intptr_t)id);

    char *safe_name = g_utf8_make_valid(name, -1);
    GtkWidget *title = gtk_label_new(safe_name);
    gtk_label_set_xalign(GTK_LABEL(title), 0);
    gtk_label_set_ellipsize(GTK_LABEL(title), PANGO_ELLIPSIZE_END);
    gtk_widget_set_tooltip_text(title, safe_name);
    gtk_style_context_add_class(gtk_widget_get_style_context(title), "slot-title");
    g_free(safe_name);

    GtkWidget *play = gtk_button_new_with_label("Reproducir");
    g_object_set_data(G_OBJECT(play), "sound-id", (gpointer)(intptr_t)id);
    g_signal_connect(play, "clicked", G_CALLBACK(click_play), view);
    char *label = *shortcut != '\0' ? g_strdup_printf("Tecla %c", g_ascii_toupper(*shortcut)) : g_strdup("Asignar tecla…");
    GtkWidget *key = gtk_button_new_with_label(label);
    g_free(label);
    g_object_set_data(G_OBJECT(key), "sound-id", (gpointer)(intptr_t)id);
    g_object_set_data_full(G_OBJECT(key), "shortcut", g_strdup(shortcut), g_free);
    g_signal_connect(key, "clicked", G_CALLBACK(open_bind), view);

    gtk_box_pack_start(GTK_BOX(slot), title, FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(slot), play, FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(slot), key, FALSE, FALSE, 0);
    gtk_container_add(GTK_CONTAINER(view->slots), slot);
    gtk_widget_show_all(gtk_widget_get_parent(slot));
}

void board_show_slots(BoardView *view, int has_slots) {
    gtk_stack_set_visible_child_name(GTK_STACK(view->stack), has_slots ? "slots" : "empty");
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
    GList *children = gtk_container_get_children(GTK_CONTAINER(view->slots));
    for (GList *item = children; item != NULL; item = item->next) {
        GtkWidget *slot = gtk_bin_get_child(GTK_BIN(item->data));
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
