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
    GHashTable *translations;
    GtkWidget *window;
    GtkWidget *stack;
    GtkWidget *scroll;
    GtkWidget *slots;
    GtkWidget *drop_zone;
    GtkWidget *drop_hint;
    GtkWidget *ghost_slot;
    GtkWidget *stop;
    GtkWidget *pause;
    int64_t focused_sound;
    GtkWidget *restore_focus;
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
    GtkWidget *update_dialog;
    GtkWidget *update_title;
    GtkWidget *update_body;
    GtkWidget *update_progress;
    GtkWidget *update_icon;
    GtkWidget *update_primary;
    GtkWidget *update_secondary;
    GtkWidget *update_skip;
    GtkWidget *edit_dialog;
    GtkWidget *settings_status_label;
    GtkWidget *settings_diag_label;
};

static const char *tr(BoardView *view, const char *key) {
    const char *text = g_hash_table_lookup(view->translations, key);
    if (text) return text;
    char *translated = boardGoText(view->handle, (char *)key);
    g_hash_table_insert(view->translations, g_strdup(key), translated);
    return translated;
}

static GtkWidget *translate_label(BoardView *view, GtkWidget *widget, const char *key) {
    g_object_set_data(G_OBJECT(widget), "translation-key", (gpointer)key);
    g_object_set(widget, "label", tr(view, key), NULL);
    return widget;
}

static void refresh_labels(GtkWidget *widget, gpointer data) {
    BoardView *view = data;
    const char *key = g_object_get_data(G_OBJECT(widget), "translation-key");
    if (key) g_object_set(widget, "label", tr(view, key), NULL);
    if (GTK_IS_CONTAINER(widget)) {
        gtk_container_forall(GTK_CONTAINER(widget), refresh_labels, view);
    }
}

static void click_update(GtkWidget *button, gpointer data) {
    BoardView *view = data;
    boardGoUpdate(view->handle, GPOINTER_TO_INT(g_object_get_data(G_OBJECT(button), "update-action")));
}

static gboolean close_update(GtkWidget *dialog, GdkEvent *event, gpointer data) {
    (void)dialog;
    (void)event;
    BoardView *view = data;
    boardGoUpdate(view->handle, -1);
    return TRUE;
}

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
    GtkWidget *focus = gtk_window_get_focus(GTK_WINDOW(view->window));
    if (event->keyval == GDK_KEY_Tab || event->keyval == GDK_KEY_ISO_Left_Tab ||
        event->keyval == GDK_KEY_Return || event->keyval == GDK_KEY_KP_Enter ||
        (event->keyval == GDK_KEY_space && (GTK_IS_BUTTON(focus) || GTK_IS_FLOW_BOX_CHILD(focus)))) {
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
    GtkWidget *dialog = gtk_file_chooser_dialog_new(tr(view, "import_audio"), GTK_WINDOW(view->window),
        GTK_FILE_CHOOSER_ACTION_OPEN, tr(view, "cancel"), GTK_RESPONSE_CANCEL,
        tr(view, "import"), GTK_RESPONSE_ACCEPT, NULL);
    gtk_window_set_modal(GTK_WINDOW(dialog), TRUE);
    gtk_window_set_destroy_with_parent(GTK_WINDOW(dialog), TRUE);
    gtk_file_chooser_set_local_only(GTK_FILE_CHOOSER(dialog), TRUE);
    gtk_file_chooser_set_select_multiple(GTK_FILE_CHOOSER(dialog), TRUE);
    GtkFileFilter *filter = gtk_file_filter_new();
    boardGoPopulateAudioFilter(view->handle, filter);
    gtk_file_chooser_add_filter(GTK_FILE_CHOOSER(dialog), filter);
    g_signal_connect(dialog, "response", G_CALLBACK(import_response), view);
    gtk_widget_show_all(dialog);
}

static void save_shortcut(GtkWidget *dialog, BoardView *view, const char *key) {
    int64_t id = (intptr_t)g_object_get_data(G_OBJECT(dialog), "sound-id");
    char *error = boardGoBind(view->handle, id, (char *)key);
    if (error != NULL) {
        GtkWidget *feedback = g_object_get_data(G_OBJECT(dialog), "shortcut-feedback");
        gtk_label_set_text(GTK_LABEL(feedback), error);
        gtk_widget_show(feedback);
        free(error);
        return;
    }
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

void board_open_bind(BoardView *view, int64_t id, int has_key) {
    view->capturing_hotkey = TRUE;
    boardGoSetCapturing(view->handle, 1);

    GtkWidget *dialog = gtk_dialog_new_with_buttons(tr(view, "bind_shortcut"), GTK_WINDOW(view->window),
        GTK_DIALOG_MODAL | GTK_DIALOG_DESTROY_WITH_PARENT,
        tr(view, "cancel"), GTK_RESPONSE_CANCEL, NULL);
    gtk_style_context_add_class(gtk_widget_get_style_context(dialog), "bind-dialog");
    if (has_key) {
        gtk_dialog_add_button(GTK_DIALOG(dialog), tr(view, "clear_shortcut"), GTK_RESPONSE_REJECT);
    }

    GtkWidget *content = gtk_dialog_get_content_area(GTK_DIALOG(dialog));
    gtk_container_set_border_width(GTK_CONTAINER(content), 16);
    gtk_box_set_spacing(GTK_BOX(content), 10);

    GtkWidget *capture_box = gtk_label_new(tr(view, "capture_shortcut"));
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

    g_object_set_data(G_OBJECT(dialog), "sound-id", (gpointer)(intptr_t)id);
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

static void click_stop(GtkButton *button, gpointer data) {
    (void)button;
    BoardView *view = data;
    boardGoAction(view->handle, BOARD_STOP, 0);
}

static void click_pause(GtkButton *button, gpointer data) {
    (void)button;
    BoardView *view = data;
    boardGoAction(view->handle, BOARD_PAUSE, 0);
}

static int volume_level(GtkWidget *scale) {
    return (int)gtk_range_get_value(GTK_RANGE(scale));
}

static char *format_volume(GtkScale *scale, gdouble value, gpointer data) {
    (void)scale; (void)data;
    return g_strdup_printf("%.0f%%", value);
}

static GtkWidget *volume_slider(int level, int limit, const char *label) {
    GtkWidget *scale = gtk_scale_new_with_range(GTK_ORIENTATION_HORIZONTAL, 0, limit, 1);
    gtk_scale_set_digits(GTK_SCALE(scale), 0);
    gtk_scale_set_value_pos(GTK_SCALE(scale), GTK_POS_RIGHT);
    gtk_range_set_value(GTK_RANGE(scale), level);
    atk_object_set_name(gtk_widget_get_accessible(scale), label);
    g_signal_connect(scale, "format-value", G_CALLBACK(format_volume), NULL);
    return scale;
}

static void read_effective_volume(BoardView *view, GtkWidget *label, int master, int clip) {
    char *text = boardGoEffectiveVolume(view->handle, master, clip);
    gtk_label_set_text(GTK_LABEL(label), text);
    free(text);
}

static void edit_volume_changed(GtkRange *range, gpointer data) {
    GtkWidget *dialog = data;
    GtkWidget *label = g_object_get_data(G_OBJECT(dialog), "edit-effective-volume");
    int master = GPOINTER_TO_INT(g_object_get_data(G_OBJECT(dialog), "master-volume"));
    read_effective_volume(g_object_get_data(G_OBJECT(dialog), "board-view"), label, master, volume_level(GTK_WIDGET(range)));
}

typedef struct {
    BoardView *view;
    GtkWidget *entry[4], *summary, *wave, *preview, *loop;
    int duration, count, handle;
    float peaks[512];
} RegionUI;

static char *region_text(RegionUI *r, int index) {
    return (char *)gtk_entry_get_text(GTK_ENTRY(r->entry[index]));
}

static void region_changed(GtkWidget *widget, gpointer data) {
    (void)widget;
    RegionUI *r = data;
    if (!r->duration) return;
    char *text = boardGoRegionLabel(r->view->handle, region_text(r,0),region_text(r,1),region_text(r,2),region_text(r,3),r->duration);
    gtk_label_set_text(GTK_LABEL(r->summary),text);
    free(text);
    gtk_widget_queue_draw(r->wave);
}

static gboolean draw_region(GtkWidget *widget, cairo_t *cr, gpointer data) {
    RegionUI *r=data;
    double w=gtk_widget_get_allocated_width(widget), h=gtk_widget_get_allocated_height(widget);
    cairo_set_source_rgb(cr,.08,.07,.11);
    cairo_paint(cr);
    if (!r->duration || !r->count) return FALSE;
    double start=CLAMP(g_ascii_strtod(region_text(r,0),NULL)/r->duration,0,1);
    double end=g_ascii_strtod(region_text(r,1),NULL);
    end=end>0?CLAMP(end/r->duration,0,1):1;
    cairo_set_source_rgb(cr,.18,.14,.29);
    cairo_rectangle(cr,start*w,0,MAX(0,end-start)*w,h);
    cairo_fill(cr);
    cairo_set_source_rgb(cr,.66,.55,.98);
    for(int i=0;i<r->count;i++){
        double x=(i+.5)*w/r->count, amplitude=r->peaks[i]*(h/2-3);
        cairo_move_to(cr,x,h/2-amplitude);cairo_line_to(cr,x,h/2+amplitude);
    }
    cairo_stroke(cr);
    cairo_rectangle(cr,MIN(w-2,start*w),0,2,h);
    cairo_rectangle(cr,MIN(w-2,end*w),0,2,h);
    cairo_fill(cr);
    return FALSE;
}

static void drag_region(GtkWidget *widget, RegionUI *r, double x) {
    int point=(int)(CLAMP(x/MAX(1,gtk_widget_get_allocated_width(widget)),0,1)*r->duration);
    if(r->handle<0)r->handle=boardGoRegionDrag(region_text(r,0),region_text(r,1),-1,r->duration,point);
    int value=boardGoRegionDrag(region_text(r,0),region_text(r,1),r->handle,r->duration,point);
    char buf[32];
    g_snprintf(buf,sizeof(buf),"%d",value);
    gtk_entry_set_text(GTK_ENTRY(r->entry[r->handle]),buf);
}

static gboolean region_press(GtkWidget *widget,GdkEventButton *event,gpointer data){
    RegionUI *r=data;
    if(event->button!=1||!r->duration)return FALSE;
    r->handle=-1;drag_region(widget,r,event->x);gtk_grab_add(widget);return TRUE;
}
static gboolean region_motion(GtkWidget *widget,GdkEventMotion *event,gpointer data){
    RegionUI *r=data;
    if(r->handle<0)return FALSE;
    drag_region(widget,r,event->x);return TRUE;
}
static gboolean region_release(GtkWidget *widget,GdkEventButton *event,gpointer data){
    RegionUI *r=data;
    if(event->button!=1||r->handle<0)return FALSE;
    drag_region(widget,r,event->x);r->handle=-1;gtk_grab_remove(widget);return TRUE;
}

void board_editor_audio(BoardView *view,int duration,const float *peaks,int count,const char *error){
    if(!view->edit_dialog)return;
    RegionUI *r=g_object_get_data(G_OBJECT(view->edit_dialog),"region");
    if(r->duration)return;
    r->duration=duration;r->count=count;
    if(count)memcpy(r->peaks,peaks,count*sizeof(float));
    gtk_widget_set_sensitive(r->preview,duration>0);
    if(error){gtk_label_set_text(GTK_LABEL(r->summary),error);return;}
    region_changed(NULL,r);
}

void board_editor_error(BoardView *view,const char *message){
    if(view->edit_dialog){
        GtkWidget *feedback=g_object_get_data(G_OBJECT(view->edit_dialog),"edit-feedback");
        gtk_label_set_text(GTK_LABEL(feedback),message);
    }
}

void board_editor_preview(BoardView *view,int active){
    if(!view->edit_dialog)return;
    RegionUI *r=g_object_get_data(G_OBJECT(view->edit_dialog),"region");
    gtk_button_set_label(GTK_BUTTON(r->preview),active?tr(view, "stop_preview"):tr(view, "preview"));
}

static void edit_response(GtkDialog *dialog,gint response,gpointer data){
    BoardView *view=data;
    if(response==GTK_RESPONSE_ACCEPT||response==GTK_RESPONSE_APPLY){
        RegionUI *r=g_object_get_data(G_OBJECT(dialog),"region");
        GtkEntry *entry=g_object_get_data(G_OBJECT(dialog),"sound-name");
        GtkWidget *volume=g_object_get_data(G_OBJECT(dialog),"sound-volume");
        char *error=boardGoRegion(view->handle,response==GTK_RESPONSE_APPLY,(char *)gtk_entry_get_text(entry),volume_level(volume),
            region_text(r,0),region_text(r,1),region_text(r,2),region_text(r,3),gtk_toggle_button_get_active(GTK_TOGGLE_BUTTON(r->loop)));
        GtkWidget *feedback=g_object_get_data(G_OBJECT(dialog),"edit-feedback");
        gtk_label_set_text(GTK_LABEL(feedback),error?error:"");
        if(error){free(error);return;}
        if(response==GTK_RESPONSE_APPLY)return;
    }
    gtk_widget_destroy(GTK_WIDGET(dialog));
}

static void edit_destroyed(GtkWidget *dialog,gpointer data){
    BoardView *view=data;
    view->edit_dialog=NULL;
    boardGoRegion(view->handle,2,NULL,0,NULL,NULL,NULL,NULL,0);
    bind_destroyed(dialog,data);
}

void board_open_edit(BoardView *view, int64_t id, const char *name, const char *details, int level, int master, int limit, int start, int end, int in, int out, int loop) {
    GtkWidget *dialog = gtk_dialog_new_with_buttons(tr(view, "edit_sound"), GTK_WINDOW(view->window),
        GTK_DIALOG_MODAL | GTK_DIALOG_DESTROY_WITH_PARENT, tr(view, "cancel"), GTK_RESPONSE_CANCEL,
        tr(view, "save_changes"), GTK_RESPONSE_ACCEPT, NULL);
    gtk_window_set_default_size(GTK_WINDOW(dialog), 470, -1);
    gtk_dialog_set_default_response(GTK_DIALOG(dialog), GTK_RESPONSE_ACCEPT);
    gtk_style_context_add_class(gtk_widget_get_style_context(dialog), "settings-dialog");
    GtkWidget *save = gtk_dialog_get_widget_for_response(GTK_DIALOG(dialog), GTK_RESPONSE_ACCEPT);
    gtk_style_context_add_class(gtk_widget_get_style_context(save), "primary");
    GtkWidget *content = gtk_dialog_get_content_area(GTK_DIALOG(dialog));
    gtk_container_set_border_width(GTK_CONTAINER(content), 20);
    gtk_box_set_spacing(GTK_BOX(content), 10);
    GtkWidget *label = gtk_label_new_with_mnemonic(tr(view, "sound_name_mnemonic"));
    gtk_label_set_xalign(GTK_LABEL(label), 0);
    GtkWidget *entry = gtk_entry_new();
    char *safe_name = g_utf8_make_valid(name, -1);
    gtk_entry_set_text(GTK_ENTRY(entry), safe_name);
    g_free(safe_name);
    gtk_entry_set_activates_default(GTK_ENTRY(entry), TRUE);
    gtk_label_set_mnemonic_widget(GTK_LABEL(label), entry);
    GtkWidget *metadata = gtk_label_new(details);
    gtk_label_set_xalign(GTK_LABEL(metadata), 0);
    gtk_style_context_add_class(gtk_widget_get_style_context(metadata), "muted");
    GtkWidget *volume_title = gtk_label_new_with_mnemonic(tr(view, "clip_volume_mnemonic"));
    gtk_label_set_xalign(GTK_LABEL(volume_title), 0);
    GtkWidget *volume = volume_slider(level, limit, tr(view, "clip_volume"));
    gtk_label_set_mnemonic_widget(GTK_LABEL(volume_title), volume);
    GtkWidget *effective = gtk_label_new(NULL);
    gtk_label_set_xalign(GTK_LABEL(effective), 0);
    gtk_style_context_add_class(gtk_widget_get_style_context(effective), "muted");
    read_effective_volume(view, effective, master, level);
    RegionUI *r=g_new0(RegionUI,1);
    r->handle=-1;
    view->edit_dialog=dialog;
    r->view = view;
    g_object_set_data(G_OBJECT(dialog), "board-view", view);
    g_object_set_data_full(G_OBJECT(dialog),"region",r,g_free);
    r->wave=gtk_drawing_area_new();
    gtk_widget_set_size_request(r->wave,-1,82);
    gtk_widget_add_events(r->wave,GDK_BUTTON_PRESS_MASK|GDK_BUTTON_RELEASE_MASK|GDK_POINTER_MOTION_MASK);
    g_signal_connect(r->wave,"draw",G_CALLBACK(draw_region),r);
    g_signal_connect(r->wave,"button-press-event",G_CALLBACK(region_press),r);
    g_signal_connect(r->wave,"motion-notify-event",G_CALLBACK(region_motion),r);
    g_signal_connect(r->wave,"button-release-event",G_CALLBACK(region_release),r);
    r->summary=gtk_label_new(tr(view, "analyzing_audio"));
    gtk_label_set_xalign(GTK_LABEL(r->summary),0);
    r->preview=gtk_dialog_add_button(GTK_DIALOG(dialog),tr(view, "preview"),GTK_RESPONSE_APPLY);
    gtk_widget_set_sensitive(r->preview,FALSE);
    GtkWidget *grid=gtk_grid_new();
    gtk_grid_set_column_spacing(GTK_GRID(grid),8);
    const char *titles[]={tr(view, "start_ms"),tr(view, "end_ms"),tr(view, "fade_in_ms"),tr(view, "fade_out_ms")};
    int values[]={start,end,in,out};
    for(int i=0;i<4;i++){
        GtkWidget *title=gtk_label_new(titles[i]);
        r->entry[i]=gtk_entry_new();
        gtk_entry_set_width_chars(GTK_ENTRY(r->entry[i]),8);
        gtk_entry_set_input_purpose(GTK_ENTRY(r->entry[i]),GTK_INPUT_PURPOSE_DIGITS);
        atk_object_set_name(gtk_widget_get_accessible(r->entry[i]),titles[i]);
        if(values[i]){
            char text[32];g_snprintf(text,sizeof(text),"%d",values[i]);gtk_entry_set_text(GTK_ENTRY(r->entry[i]),text);
        }
        gtk_grid_attach(GTK_GRID(grid),title,i,0,1,1);
        gtk_grid_attach(GTK_GRID(grid),r->entry[i],i,1,1,1);
        g_signal_connect(r->entry[i],"changed",G_CALLBACK(region_changed),r);
    }
    gtk_entry_set_placeholder_text(GTK_ENTRY(r->entry[0]),"0");
    gtk_entry_set_placeholder_text(GTK_ENTRY(r->entry[1]),tr(view, "until_end"));
    r->loop=gtk_check_button_new_with_label(tr(view, "loop"));
    gtk_toggle_button_set_active(GTK_TOGGLE_BUTTON(r->loop),loop);
    GtkWidget *error = gtk_label_new(NULL);
    gtk_label_set_xalign(GTK_LABEL(error), 0);
    gtk_label_set_line_wrap(GTK_LABEL(error), TRUE);
    gtk_style_context_add_class(gtk_widget_get_style_context(error), "error");
    gtk_box_pack_start(GTK_BOX(content), label, FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(content), entry, FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(content), metadata, FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(content), r->wave, FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(content), r->summary, FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(content), grid, FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(content), r->loop, FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(content), volume_title, FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(content), volume, FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(content), effective, FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(content), error, FALSE, FALSE, 0);
    g_object_set_data(G_OBJECT(dialog), "sound-id", (gpointer)(intptr_t)id);
    g_object_set_data(G_OBJECT(dialog), "sound-name", entry);
    g_object_set_data(G_OBJECT(dialog), "sound-volume", volume);
    g_object_set_data(G_OBJECT(dialog), "master-volume", GINT_TO_POINTER(master));
    g_object_set_data(G_OBJECT(dialog), "edit-effective-volume", effective);
    g_signal_connect(volume, "value-changed", G_CALLBACK(edit_volume_changed), dialog);
    g_object_set_data(G_OBJECT(dialog), "edit-feedback", error);
    g_signal_connect(dialog, "response", G_CALLBACK(edit_response), view);
    g_signal_connect(dialog, "destroy", G_CALLBACK(edit_destroyed), view);
    boardGoSetCapturing(view->handle, 1);
    gtk_widget_show_all(dialog);
    gtk_widget_grab_focus(entry);
}

typedef struct {
    BoardView *view;
    GtkWidget *master;
    GtkWidget *list;
    GtkWidget *feedback;
    int limit;
    gboolean updating;
} VolumePanel;

static void refresh_volume_row(VolumePanel *panel, GtkWidget *scale) {
    GtkWidget *label = g_object_get_data(G_OBJECT(scale), "effective-volume");
    read_effective_volume(panel->view, label, volume_level(panel->master), volume_level(scale));
}

static void refresh_volume_rows(VolumePanel *panel) {
    GList *rows = gtk_container_get_children(GTK_CONTAINER(panel->list));
    for (GList *row = rows; row; row = row->next) {
        GtkWidget *scale = g_object_get_data(G_OBJECT(row->data), "volume-scale");
        refresh_volume_row(panel, scale);
    }
    g_list_free(rows);
}

static void save_volume_level(VolumePanel *panel, GtkWidget *scale) {
    int level = volume_level(scale);
    int saved = GPOINTER_TO_INT(g_object_get_data(G_OBJECT(scale), "saved-volume"));
    if (level == saved) return;
    int64_t id = (intptr_t)g_object_get_data(G_OBJECT(scale), "sound-id");
    char *error = boardGoSetVolume(panel->view->handle, id, level);
    gtk_label_set_text(GTK_LABEL(panel->feedback), error ? error : "");
    if (error) {
        panel->updating = TRUE;
        gtk_range_set_value(GTK_RANGE(scale), saved);
        panel->updating = FALSE;
        if (scale == panel->master) refresh_volume_rows(panel);
        else refresh_volume_row(panel, scale);
        free(error);
        return;
    }
    g_object_set_data(G_OBJECT(scale), "saved-volume", GINT_TO_POINTER(level));
}

static void volume_changed(GtkRange *range, gpointer data) {
    VolumePanel *panel = data;
    if (panel->updating) return;
    GtkWidget *scale = GTK_WIDGET(range);
    if (scale == panel->master) refresh_volume_rows(panel);
    else refresh_volume_row(panel, scale);
    if (!g_object_get_data(G_OBJECT(scale), "dragging-volume")) {
        save_volume_level(panel, scale);
    }
}

static gboolean volume_drag_start(GtkWidget *scale, GdkEventButton *event, gpointer data) {
    (void)data;
    if (event->button == GDK_BUTTON_PRIMARY) {
        g_object_set_data(G_OBJECT(scale), "dragging-volume", GINT_TO_POINTER(TRUE));
    }
    return FALSE;
}

static gboolean volume_drag_end(GtkWidget *scale, GdkEventButton *event, gpointer data) {
    if (event->button == GDK_BUTTON_PRIMARY) {
        g_object_set_data(G_OBJECT(scale), "dragging-volume", NULL);
        save_volume_level(data, scale);
    }
    return FALSE;
}

static void connect_mixer_scale(VolumePanel *panel, GtkWidget *scale, int64_t id, int level) {
    g_object_set_data(G_OBJECT(scale), "sound-id", (gpointer)(intptr_t)id);
    g_object_set_data(G_OBJECT(scale), "saved-volume", GINT_TO_POINTER(level));
    g_signal_connect(scale, "value-changed", G_CALLBACK(volume_changed), panel);
    g_signal_connect(scale, "button-press-event", G_CALLBACK(volume_drag_start), panel);
    g_signal_connect(scale, "button-release-event", G_CALLBACK(volume_drag_end), panel);
}

static void reset_volume(GtkButton *button, gpointer data) {
    (void)button;
    VolumePanel *panel = data;
    char *error = boardGoResetVolumes(panel->view->handle);
    gtk_label_set_text(GTK_LABEL(panel->feedback), error ? error : "");
    if (error) {
        free(error);
        return;
    }
    panel->updating = TRUE;
    gtk_range_set_value(GTK_RANGE(panel->master), panel->limit);
    g_object_set_data(G_OBJECT(panel->master), "saved-volume", GINT_TO_POINTER(panel->limit));
    GList *rows = gtk_container_get_children(GTK_CONTAINER(panel->list));
    for (GList *row = rows; row; row = row->next) {
        GtkWidget *scale = g_object_get_data(G_OBJECT(row->data), "volume-scale");
        gtk_range_set_value(GTK_RANGE(scale), panel->limit);
        g_object_set_data(G_OBJECT(scale), "saved-volume", GINT_TO_POINTER(panel->limit));
        refresh_volume_row(panel, scale);
    }
    g_list_free(rows);
    panel->updating = FALSE;
}

static void open_volume(GtkButton *button, gpointer data) {
    (void)button;
    BoardView *view = data;
    GtkWidget *dialog = gtk_dialog_new_with_buttons(tr(view, "volume"), GTK_WINDOW(view->window),
        GTK_DIALOG_MODAL | GTK_DIALOG_DESTROY_WITH_PARENT, tr(view, "close"), GTK_RESPONSE_CLOSE, NULL);
    gtk_window_set_default_size(GTK_WINDOW(dialog), 540, 500);
    gtk_style_context_add_class(gtk_widget_get_style_context(dialog), "settings-dialog");
    GtkWidget *content = gtk_dialog_get_content_area(GTK_DIALOG(dialog));
    gtk_container_set_border_width(GTK_CONTAINER(content), 20);
    gtk_box_set_spacing(GTK_BOX(content), 10);
    VolumePanel *panel = g_new0(VolumePanel, 1);
    panel->view = view;
    panel->limit = boardGoVolumeLimit();
    g_object_set_data_full(G_OBJECT(dialog), "volume-panel", panel, g_free);

    GtkWidget *header = gtk_box_new(GTK_ORIENTATION_HORIZONTAL, 10);
    GtkWidget *master_title = gtk_label_new_with_mnemonic(tr(view, "master_volume_mnemonic"));
    gtk_style_context_add_class(gtk_widget_get_style_context(master_title), "section-title");
    gtk_box_pack_start(GTK_BOX(header), master_title, FALSE, FALSE, 0);
    GtkWidget *reset = gtk_button_new_with_label(tr(view, "reset_volumes"));
    gtk_box_pack_end(GTK_BOX(header), reset, FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(content), header, FALSE, FALSE, 0);
    int master = boardGoMasterVolume(view->handle);
    panel->master = volume_slider(master, panel->limit, tr(view, "master_volume"));
    g_object_set_data(G_OBJECT(dialog), "master-scale", panel->master);
    gtk_label_set_mnemonic_widget(GTK_LABEL(master_title), panel->master);
    gtk_box_pack_start(GTK_BOX(content), panel->master, FALSE, FALSE, 0);

    GtkWidget *title = gtk_label_new(tr(view, "volume_per_sound"));
    gtk_label_set_xalign(GTK_LABEL(title), 0);
    gtk_style_context_add_class(gtk_widget_get_style_context(title), "section-title");
    gtk_box_pack_start(GTK_BOX(content), title, FALSE, FALSE, 0);
    GtkWidget *scroll = gtk_scrolled_window_new(NULL, NULL);
    gtk_scrolled_window_set_policy(GTK_SCROLLED_WINDOW(scroll), GTK_POLICY_NEVER, GTK_POLICY_AUTOMATIC);
    panel->list = gtk_list_box_new();
    gtk_list_box_set_selection_mode(GTK_LIST_BOX(panel->list), GTK_SELECTION_NONE);
    GtkWidget *empty = gtk_label_new(tr(view, "no_sounds"));
    gtk_widget_show(empty);
    gtk_list_box_set_placeholder(GTK_LIST_BOX(panel->list), empty);
    boardGoVolumeRows(view->handle, dialog);
    gtk_container_add(GTK_CONTAINER(scroll), panel->list);
    gtk_box_pack_start(GTK_BOX(content), scroll, TRUE, TRUE, 0);

    panel->feedback = gtk_label_new("");
    gtk_label_set_xalign(GTK_LABEL(panel->feedback), 0);
    gtk_label_set_line_wrap(GTK_LABEL(panel->feedback), TRUE);
    gtk_style_context_add_class(gtk_widget_get_style_context(panel->feedback), "error");
    gtk_box_pack_start(GTK_BOX(content), panel->feedback, FALSE, FALSE, 0);
    connect_mixer_scale(panel, panel->master, 0, master);
    g_signal_connect(reset, "clicked", G_CALLBACK(reset_volume), panel);
    g_signal_connect(dialog, "response", G_CALLBACK(gtk_widget_destroy), NULL);
    gtk_widget_show_all(dialog);
}

void board_add_volume_row(GtkWidget *dialog, int64_t id, const char *name, int level) {
    VolumePanel *panel = g_object_get_data(G_OBJECT(dialog), "volume-panel");
    GtkWidget *row = gtk_list_box_row_new();
    GtkWidget *box = gtk_box_new(GTK_ORIENTATION_VERTICAL, 6);
    gtk_style_context_add_class(gtk_widget_get_style_context(box), "volume-row");
    GtkWidget *header = gtk_box_new(GTK_ORIENTATION_HORIZONTAL, 8);
    char *safe_name = g_utf8_make_valid(name, -1);
    GtkWidget *title = gtk_label_new(safe_name);
    gtk_label_set_ellipsize(GTK_LABEL(title), PANGO_ELLIPSIZE_END);
    gtk_label_set_xalign(GTK_LABEL(title), 0);
    char *scale_name = boardGoTextArg(panel->view->handle, "sound_volume", safe_name);
    GtkWidget *scale = volume_slider(level, panel->limit, scale_name);
    free(scale_name);
    g_free(safe_name);
    GtkWidget *effective = gtk_label_new(NULL);
    gtk_style_context_add_class(gtk_widget_get_style_context(effective), "muted");
    g_object_set_data(G_OBJECT(scale), "effective-volume", effective);
    g_object_set_data(G_OBJECT(row), "volume-scale", scale);
    gtk_box_pack_start(GTK_BOX(header), title, TRUE, TRUE, 0);
    gtk_box_pack_end(GTK_BOX(header), effective, FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(box), header, FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(box), scale, FALSE, FALSE, 0);
    gtk_container_add(GTK_CONTAINER(row), box);
    gtk_list_box_insert(GTK_LIST_BOX(panel->list), row, -1);
    refresh_volume_row(panel, scale);
    connect_mixer_scale(panel, scale, id, level);
}

static void settings_changed(GtkWidget *widget, gpointer data) {
    (void)widget;
    BoardView *view = data;
    if (!view->settings_dialog) return;
    GtkWidget *sw = g_object_get_data(G_OBJECT(view->settings_dialog), "global-switch");
    GtkWidget *be = g_object_get_data(G_OBJECT(view->settings_dialog), "backend-combo");
    gboolean global_on = gtk_switch_get_active(GTK_SWITCH(sw));
    const char *backend_id = gtk_combo_box_get_active_id(GTK_COMBO_BOX(be));
    boardGoSaveInputSettings(view->handle, global_on ? 1 : 0,
        (char *)(backend_id ? backend_id : "auto"));
}

static void sort_changed(GtkComboBox *combo, gpointer data) {
    BoardView *view = data;
    const char *sort_id = gtk_combo_box_get_active_id(combo);
    if (sort_id) {
        boardGoSortSounds(view->handle, (char *)sort_id);
    }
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
}

static void language_changed(GtkComboBox *combo, gpointer data) {
    BoardView *view = data;
    const char *id = gtk_combo_box_get_active_id(combo);
    if (!id) return;
    char *restore = boardGoSetLanguage(view->handle, (char *)id);
    if (restore) {
        g_signal_handlers_block_by_func(combo, G_CALLBACK(language_changed), view);
        gtk_combo_box_set_active_id(combo, restore);
        g_signal_handlers_unblock_by_func(combo, G_CALLBACK(language_changed), view);
        free(restore);
    }
}

static void refresh_settings_version(BoardView *view, GtkWidget *label) {
    char *text = boardGoTextArg(view->handle, "installed_version",
        view->app_version ? view->app_version : "dev");
    gtk_label_set_text(GTK_LABEL(label), text);
    free(text);
}

void board_retranslate(BoardView *view) {
    g_hash_table_remove_all(view->translations);
    refresh_labels(view->window, view);
    if (!view->settings_dialog) return;

    GObject *dialog = G_OBJECT(view->settings_dialog);
    gtk_window_set_title(GTK_WINDOW(dialog), tr(view, "settings"));
    refresh_labels(GTK_WIDGET(dialog), view);
    refresh_settings_version(view, g_object_get_data(dialog, "version-label"));

    GtkComboBoxText *sort = g_object_get_data(dialog, "sort-combo");
    GtkComboBoxText *backend = g_object_get_data(dialog, "backend-combo");
    g_signal_handlers_block_by_func(sort, G_CALLBACK(sort_changed), view);
    g_signal_handlers_block_by_func(backend, G_CALLBACK(settings_changed), view);
    gtk_combo_box_text_remove_all(sort);
    gtk_combo_box_text_remove_all(backend);
    boardGoPopulateSettings(view->handle, sort, backend);
    gtk_combo_box_set_active_id(GTK_COMBO_BOX(sort), view->sort_mode);
    gtk_combo_box_set_active_id(GTK_COMBO_BOX(backend), view->backend_mode);
    g_signal_handlers_unblock_by_func(sort, G_CALLBACK(sort_changed), view);
    g_signal_handlers_unblock_by_func(backend, G_CALLBACK(settings_changed), view);
}

static void open_settings(GtkButton *button, gpointer data) {
    (void)button;
    BoardView *view = data;
    if (view->settings_dialog) {
        gtk_window_present(GTK_WINDOW(view->settings_dialog));
        return;
    }
    GtkWidget *dialog = gtk_dialog_new_with_buttons(tr(view, "settings"), GTK_WINDOW(view->window),
        GTK_DIALOG_DESTROY_WITH_PARENT, tr(view, "close"), GTK_RESPONSE_CLOSE, NULL);
    translate_label(view, gtk_dialog_get_widget_for_response(GTK_DIALOG(dialog), GTK_RESPONSE_CLOSE), "close");
    gtk_window_set_default_size(GTK_WINDOW(dialog), 480, -1);
    gtk_style_context_add_class(gtk_widget_get_style_context(dialog), "settings-dialog");

    GtkWidget *content = gtk_dialog_get_content_area(GTK_DIALOG(dialog));
    gtk_container_set_border_width(GTK_CONTAINER(content), 18);
    gtk_box_set_spacing(GTK_BOX(content), 12);

    GtkWidget *tabs = gtk_notebook_new();
    gtk_box_pack_start(GTK_BOX(content), tabs, TRUE, TRUE, 0);
    GtkWidget *general = gtk_box_new(GTK_ORIENTATION_VERTICAL, 12);
    GtkWidget *playback = gtk_box_new(GTK_ORIENTATION_VERTICAL, 12);
    GtkWidget *hotkeys = gtk_box_new(GTK_ORIENTATION_VERTICAL, 12);
    gtk_container_set_border_width(GTK_CONTAINER(general), 14);
    gtk_container_set_border_width(GTK_CONTAINER(playback), 14);
    gtk_container_set_border_width(GTK_CONTAINER(hotkeys), 14);
    gtk_notebook_append_page(GTK_NOTEBOOK(tabs), general, translate_label(view, gtk_label_new(NULL), "general"));
    gtk_notebook_append_page(GTK_NOTEBOOK(tabs), playback, translate_label(view, gtk_label_new(NULL), "playback"));
    gtk_notebook_append_page(GTK_NOTEBOOK(tabs), hotkeys, translate_label(view, gtk_label_new(NULL), "shortcuts"));
    GtkWidget *policy_title = translate_label(view, gtk_label_new(NULL), "playback_policy_heading");
    gtk_label_set_xalign(GTK_LABEL(policy_title), 0);
    gtk_style_context_add_class(gtk_widget_get_style_context(policy_title), "section-title");
    gtk_box_pack_start(GTK_BOX(playback), policy_title, FALSE, FALSE, 0);
    GtkWidget *policy_label = translate_label(view, gtk_label_new(NULL), "playback_policy");
    gtk_label_set_xalign(GTK_LABEL(policy_label), 0);
    gtk_box_pack_start(GTK_BOX(playback), policy_label, FALSE, FALSE, 0);

    /* Hotkeys globales */
    GtkWidget *hk_title = translate_label(view, gtk_label_new(NULL), "shortcut_heading_background");
    gtk_label_set_xalign(GTK_LABEL(hk_title), 0);
    gtk_style_context_add_class(gtk_widget_get_style_context(hk_title), "section-title");
    gtk_box_pack_start(GTK_BOX(hotkeys), hk_title, FALSE, FALSE, 0);

    GtkWidget *sw_row = gtk_box_new(GTK_ORIENTATION_HORIZONTAL, 10);
    GtkWidget *sw_lbl = translate_label(view, gtk_label_new(NULL), "shortcuts_minimized");
    gtk_label_set_xalign(GTK_LABEL(sw_lbl), 0);
    GtkWidget *sw = gtk_switch_new();
    gtk_switch_set_active(GTK_SWITCH(sw), view->global_enabled);
    gtk_box_pack_start(GTK_BOX(sw_row), sw_lbl, TRUE, TRUE, 0);
    gtk_box_pack_start(GTK_BOX(sw_row), sw, FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(hotkeys), sw_row, FALSE, FALSE, 0);

    GtkWidget *be_row = gtk_box_new(GTK_ORIENTATION_HORIZONTAL, 10);
    GtkWidget *be_lbl = translate_label(view, gtk_label_new(NULL), "input_backend");
    gtk_label_set_xalign(GTK_LABEL(be_lbl), 0);
    GtkWidget *be_combo = gtk_combo_box_text_new();
    gtk_box_pack_start(GTK_BOX(be_row), be_lbl, TRUE, TRUE, 0);
    gtk_box_pack_start(GTK_BOX(be_row), be_combo, FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(hotkeys), be_row, FALSE, FALSE, 0);

    GtkWidget *st_lbl = gtk_label_new(view->backend_status ? view->backend_status : tr(view, "backend_inactive"));
    gtk_label_set_xalign(GTK_LABEL(st_lbl), 0);
    gtk_label_set_line_wrap(GTK_LABEL(st_lbl), TRUE);
    gtk_style_context_add_class(gtk_widget_get_style_context(st_lbl), "muted");
    gtk_box_pack_start(GTK_BOX(hotkeys), st_lbl, FALSE, FALSE, 0);

    GtkWidget *diag_row = gtk_box_new(GTK_ORIENTATION_HORIZONTAL, 10);
    GtkWidget *diag_title = translate_label(view, gtk_label_new(NULL), "last_global_key");
    gtk_label_set_xalign(GTK_LABEL(diag_title), 0);
    GtkWidget *diag_val = gtk_label_new((view->last_key && *view->last_key) ? view->last_key : "—");
    gtk_style_context_add_class(gtk_widget_get_style_context(diag_val), "diag-key");
    gtk_box_pack_start(GTK_BOX(diag_row), diag_title, TRUE, TRUE, 0);
    gtk_box_pack_start(GTK_BOX(diag_row), diag_val, FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(hotkeys), diag_row, FALSE, FALSE, 0);

    /* Orden */
    GtkWidget *language_row = gtk_box_new(GTK_ORIENTATION_HORIZONTAL, 10);
    GtkWidget *language_label = translate_label(view, gtk_label_new(NULL), "language");
    gtk_label_set_xalign(GTK_LABEL(language_label), 0);
    GtkWidget *language_combo = gtk_combo_box_text_new();
    atk_object_add_relationship(gtk_widget_get_accessible(language_combo), ATK_RELATION_LABELLED_BY,
        gtk_widget_get_accessible(language_label));
    boardGoPopulateLanguages(view->handle, GTK_COMBO_BOX_TEXT(language_combo));
    g_signal_connect(language_combo, "changed", G_CALLBACK(language_changed), view);
    gtk_box_pack_start(GTK_BOX(language_row), language_label, TRUE, TRUE, 0);
    gtk_box_pack_start(GTK_BOX(language_row), language_combo, FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(general), language_row, FALSE, FALSE, 0);

    GtkWidget *ord_title = translate_label(view, gtk_label_new(NULL), "sort_heading");
    gtk_label_set_xalign(GTK_LABEL(ord_title), 0);
    gtk_style_context_add_class(gtk_widget_get_style_context(ord_title), "section-title");
    gtk_box_pack_start(GTK_BOX(general), ord_title, FALSE, FALSE, 0);

    GtkWidget *ord_row = gtk_box_new(GTK_ORIENTATION_HORIZONTAL, 10);
    GtkWidget *ord_lbl = translate_label(view, gtk_label_new(NULL), "sort_by");
    gtk_label_set_xalign(GTK_LABEL(ord_lbl), 0);
    GtkWidget *ord_combo = gtk_combo_box_text_new();
    boardGoPopulateSettings(view->handle, GTK_COMBO_BOX_TEXT(ord_combo), GTK_COMBO_BOX_TEXT(be_combo));
    gtk_combo_box_set_active_id(GTK_COMBO_BOX(be_combo), view->backend_mode ? view->backend_mode : "auto");
    gtk_combo_box_set_active_id(GTK_COMBO_BOX(ord_combo), view->sort_mode ? view->sort_mode : "manual");
    gtk_box_pack_start(GTK_BOX(ord_row), ord_lbl, TRUE, TRUE, 0);
    gtk_box_pack_start(GTK_BOX(ord_row), ord_combo, FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(general), ord_row, FALSE, FALSE, 0);

    /* Assets */
    GtkWidget *as_title = translate_label(view, gtk_label_new(NULL), "assets_folder_internal");
    gtk_label_set_xalign(GTK_LABEL(as_title), 0);
    gtk_style_context_add_class(gtk_widget_get_style_context(as_title), "section-title");
    gtk_box_pack_start(GTK_BOX(general), as_title, FALSE, FALSE, 0);

    GtkWidget *as_row = gtk_box_new(GTK_ORIENTATION_HORIZONTAL, 10);
    GtkWidget *as_path = gtk_label_new(view->assets_dir ? view->assets_dir : "");
    gtk_label_set_xalign(GTK_LABEL(as_path), 0);
    gtk_label_set_ellipsize(GTK_LABEL(as_path), PANGO_ELLIPSIZE_MIDDLE);
    gtk_label_set_selectable(GTK_LABEL(as_path), TRUE);
    gtk_style_context_add_class(gtk_widget_get_style_context(as_path), "muted");
    GtkWidget *as_btn = translate_label(view, gtk_button_new(), "open_folder");
    g_signal_connect(as_btn, "clicked", G_CALLBACK(click_open_assets), view);
    gtk_box_pack_start(GTK_BOX(as_row), as_path, TRUE, TRUE, 0);
    gtk_box_pack_start(GTK_BOX(as_row), as_btn, FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(general), as_row, FALSE, FALSE, 0);

    /* Acerca de / versión */
    GtkWidget *about_row = gtk_box_new(GTK_ORIENTATION_HORIZONTAL, 10);
    GtkWidget *ver_lbl = gtk_label_new(NULL);
    refresh_settings_version(view, ver_lbl);
    gtk_label_set_xalign(GTK_LABEL(ver_lbl), 0);
    gtk_style_context_add_class(gtk_widget_get_style_context(ver_lbl), "muted");
    GtkWidget *gh_link = gtk_link_button_new_with_label(
        view->repo_url ? view->repo_url : "https://github.com/tomihq/live-engine-soundboard",
        "GitHub (@tomihq)");
    gtk_box_pack_start(GTK_BOX(about_row), ver_lbl, TRUE, TRUE, 0);
    gtk_box_pack_start(GTK_BOX(about_row), gh_link, FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(general), about_row, FALSE, FALSE, 0);

    GtkWidget *update = gtk_button_new_with_label(tr(view, "update_check"));
    gtk_widget_set_halign(update, GTK_ALIGN_END);
    g_signal_connect(update, "clicked", G_CALLBACK(click_update), view);
    gtk_box_pack_start(GTK_BOX(general), update, FALSE, FALSE, 0);
    g_object_set_data(G_OBJECT(dialog), "update-button", update);

    view->settings_dialog = dialog;
    view->settings_status_label = st_lbl;
    view->settings_diag_label = diag_val;
    g_object_set_data(G_OBJECT(dialog), "global-switch", sw);
    g_object_set_data(G_OBJECT(dialog), "backend-combo", be_combo);
    g_object_set_data(G_OBJECT(dialog), "sort-combo", ord_combo);
    g_object_set_data(G_OBJECT(dialog), "version-label", ver_lbl);

    g_signal_connect(sw, "state-set", G_CALLBACK(settings_switch_state), view);
    g_signal_connect(be_combo, "changed", G_CALLBACK(settings_changed), view);
    g_signal_connect(ord_combo, "changed", G_CALLBACK(sort_changed), view);
    g_signal_connect(dialog, "response", G_CALLBACK(gtk_widget_destroy), NULL);
    g_signal_connect(dialog, "destroy", G_CALLBACK(settings_destroyed), view);
    gtk_widget_show_all(dialog);
    boardGoSyncUpdate(view->handle);
}

int board_init(const char *css, const char *app_name) {
    if (!gtk_init_check(NULL, NULL)) {
        return 0;
    }
    g_set_application_name(app_name);
    g_object_set(gtk_settings_get_default(), "gtk-application-prefer-dark-theme", TRUE, NULL);
    GtkCssProvider *provider = gtk_css_provider_new();
    gtk_css_provider_load_from_data(provider, css, -1, NULL);
    gtk_style_context_add_provider_for_screen(gdk_screen_get_default(), GTK_STYLE_PROVIDER(provider),
        GTK_STYLE_PROVIDER_PRIORITY_APPLICATION);
    g_object_unref(provider);
    return 1;
}

void board_start_error(const char *app_name, const char *close_label, const char *message) {
    GtkWidget *dialog = gtk_message_dialog_new(NULL, GTK_DIALOG_MODAL, GTK_MESSAGE_ERROR,
        GTK_BUTTONS_NONE, "%s", app_name);
    gtk_dialog_add_button(GTK_DIALOG(dialog), close_label, GTK_RESPONSE_CLOSE);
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
    view->translations = g_hash_table_new_full(g_str_hash, g_str_equal, g_free, free);
    view->wake = wake;
    view->global_enabled = TRUE;
    view->window = gtk_window_new(GTK_WINDOW_TOPLEVEL);
    gtk_window_set_title(GTK_WINDOW(view->window), tr(view, "app_name"));
    gtk_window_set_default_size(GTK_WINDOW(view->window), 860, 520);
    gtk_widget_set_size_request(view->window, 490, 320);
    gtk_window_set_icon_name(GTK_WINDOW(view->window), "audio-x-generic");
    gtk_style_context_add_class(gtk_widget_get_style_context(view->window), "soundboard");

    GtkWidget *header = gtk_header_bar_new();
    gtk_header_bar_set_title(GTK_HEADER_BAR(header), tr(view, "app_name"));
    gtk_header_bar_set_show_close_button(GTK_HEADER_BAR(header), TRUE);
    GtkWidget *settings_btn = translate_label(view, gtk_button_new(), "settings_button");
    g_signal_connect(settings_btn, "clicked", G_CALLBACK(open_settings), view);
    gtk_header_bar_pack_end(GTK_HEADER_BAR(header), settings_btn);
    gtk_window_set_titlebar(GTK_WINDOW(view->window), header);
    gtk_widget_show_all(header);

    g_signal_connect(view->window, "delete-event", G_CALLBACK(close_window), view);
    g_signal_connect(view->window, "key-press-event", G_CALLBACK(key_pressed), view);

    GtkWidget *root = gtk_box_new(GTK_ORIENTATION_VERTICAL, 14);
    gtk_container_set_border_width(GTK_CONTAINER(root), 18);
    GtkWidget *toolbar = gtk_box_new(GTK_ORIENTATION_HORIZONTAL, 8);
    GtkWidget *add = translate_label(view, gtk_button_new(), "import_button");
    gtk_style_context_add_class(gtk_widget_get_style_context(add), "primary");
    view->stop = translate_label(view, gtk_button_new(), "stop_all");
    view->pause = gtk_button_new_with_label(tr(view, "pause"));
    GtkWidget *volume = translate_label(view, gtk_button_new(), "volume");
    gtk_widget_set_sensitive(view->pause, FALSE);
    g_signal_connect(view->pause, "clicked", G_CALLBACK(click_pause), view);
    g_signal_connect(volume, "clicked", G_CALLBACK(open_volume), view);
    gtk_widget_set_sensitive(view->stop, FALSE);
    g_signal_connect(add, "clicked", G_CALLBACK(open_import), view);
    g_signal_connect(view->stop, "clicked", G_CALLBACK(click_stop), view);
    gtk_box_pack_start(GTK_BOX(toolbar), add, FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(toolbar), view->stop, FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(toolbar), view->pause, FALSE, FALSE, 0);
    gtk_box_pack_end(GTK_BOX(toolbar), volume, FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(root), toolbar, FALSE, FALSE, 0);

    view->stack = gtk_stack_new();
    GtkWidget *empty = translate_label(view, gtk_label_new(NULL), "empty_board");
    gtk_label_set_line_wrap(GTK_LABEL(empty), TRUE);
    gtk_label_set_justify(GTK_LABEL(empty), GTK_JUSTIFY_CENTER);
    gtk_style_context_add_class(gtk_widget_get_style_context(empty), "empty");
    gtk_stack_add_named(GTK_STACK(view->stack), empty, "empty");

    view->scroll = gtk_scrolled_window_new(NULL, NULL);
    gtk_scrolled_window_set_policy(GTK_SCROLLED_WINDOW(view->scroll), GTK_POLICY_NEVER, GTK_POLICY_AUTOMATIC);
    view->slots = gtk_flow_box_new();
    gtk_flow_box_set_selection_mode(GTK_FLOW_BOX(view->slots), GTK_SELECTION_NONE);
    gtk_flow_box_set_homogeneous(GTK_FLOW_BOX(view->slots), TRUE);
    gtk_flow_box_set_column_spacing(GTK_FLOW_BOX(view->slots), 10);
    gtk_flow_box_set_row_spacing(GTK_FLOW_BOX(view->slots), 10);
    gtk_flow_box_set_max_children_per_line(GTK_FLOW_BOX(view->slots), 4);
    gtk_widget_set_valign(view->slots, GTK_ALIGN_START);
    gtk_container_add(GTK_CONTAINER(view->scroll), view->slots);
    gtk_stack_add_named(GTK_STACK(view->stack), view->scroll, "slots");

    /* Ghost slot at the end of the grid for drag & drop visual placement */
    GtkWidget *ghost = translate_label(view, gtk_label_new(NULL), "drop_add");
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
    GtkWidget *hint = translate_label(view, gtk_label_new(NULL), "drop_import");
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
    view->status = gtk_label_new(NULL);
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

int board_has_focus(BoardView *view) {
    return gtk_window_is_active(GTK_WINDOW(view->window));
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
    g_free(view->app_version);
    g_free(view->repo_url);
    close(view->wake);
    gtk_widget_destroy(view->window);
    g_hash_table_unref(view->translations);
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
    GtkWidget *focus = gtk_window_get_focus(GTK_WINDOW(view->window));
    view->focused_sound = 0;
    view->restore_focus = NULL;
    for (; focus; focus = gtk_widget_get_parent(focus)) {
        gpointer id = g_object_get_data(G_OBJECT(focus), "sound-id");
        if (id) {
            view->focused_sound = (intptr_t)id;
            break;
        }
    }
    GList *children = gtk_container_get_children(GTK_CONTAINER(view->slots));
    for (GList *item = children; item != NULL; item = item->next) {
        GtkWidget *child = GTK_WIDGET(item->data);
        if (child != view->ghost_slot) {
            gtk_widget_destroy(child);
        }
    }
    g_list_free(children);
}

static gboolean show_clip_menu(GtkWidget *tile, GdkEventButton *event, gpointer data) {
    (void)tile;
    if (!gdk_event_triggers_context_menu((GdkEvent *)event)) return FALSE;
    gtk_menu_popup_at_pointer(GTK_MENU(data), (GdkEvent *)event);
    return TRUE;
}

static void clip_menu_action(GtkMenuItem *item, gpointer data) {
    BoardView *view = data;
    int64_t id = (intptr_t)g_object_get_data(G_OBJECT(item), "sound-id");
    int action = GPOINTER_TO_INT(g_object_get_data(G_OBJECT(item), "clip-action"));
    boardGoClipAction(view->handle, id, action);
}

void board_add_clip_action(BoardView *view, GtkWidget *menu, int64_t id, int action, const char *label, int enabled) {
    GtkWidget *item = gtk_menu_item_new_with_label(label);
    g_object_set_data(G_OBJECT(item), "sound-id", (gpointer)(intptr_t)id);
    g_object_set_data(G_OBJECT(item), "clip-action", GINT_TO_POINTER(action));
    gtk_widget_set_sensitive(item, enabled);
    g_signal_connect(item, "activate", G_CALLBACK(clip_menu_action), view);
    gtk_menu_shell_append(GTK_MENU_SHELL(menu), item);
    gtk_widget_show(item);
}

GtkWidget *board_add_slot(BoardView *view, int64_t id, const char *name, const char *shortcut_label) {
    GtkWidget *slot = gtk_box_new(GTK_ORIENTATION_VERTICAL, 4);
    gtk_widget_set_size_request(slot, 164, 110);
    gtk_style_context_add_class(gtk_widget_get_style_context(slot), "slot");
    g_object_set_data(G_OBJECT(slot), "sound-id", (gpointer)(intptr_t)id);

    GtkWidget *top = gtk_box_new(GTK_ORIENTATION_HORIZONTAL, 5);
    GtkWidget *key = gtk_label_new(*shortcut_label ? shortcut_label : tr(view, "no_shortcut"));
    gtk_style_context_add_class(gtk_widget_get_style_context(key), "key-badge");
    GtkWidget *menu = gtk_menu_new();
    GtkWidget *options = gtk_menu_button_new();
    gtk_button_set_label(GTK_BUTTON(options), "⋯");
    gtk_widget_set_tooltip_text(options, tr(view, "sound_options"));
    atk_object_set_name(gtk_widget_get_accessible(options), tr(view, "sound_options"));
    gtk_style_context_add_class(gtk_widget_get_style_context(options), "mini");
    gtk_menu_button_set_popup(GTK_MENU_BUTTON(options), menu);
    gtk_box_pack_start(GTK_BOX(top), key, FALSE, FALSE, 0);
    gtk_box_pack_end(GTK_BOX(top), options, FALSE, FALSE, 0);

    char *safe_name = g_utf8_make_valid(name, -1);
    GtkWidget *play = gtk_button_new_with_label(safe_name);
    GtkWidget *title = gtk_bin_get_child(GTK_BIN(play));
    gtk_label_set_xalign(GTK_LABEL(title), 0);
    gtk_label_set_ellipsize(GTK_LABEL(title), PANGO_ELLIPSIZE_END);
    char *play_label = boardGoTextArg(view->handle, "play_sound", safe_name);
    atk_object_set_name(gtk_widget_get_accessible(play), play_label);
    gtk_widget_set_tooltip_text(play, play_label);
    free(play_label);
    g_free(safe_name);
    gtk_style_context_add_class(gtk_widget_get_style_context(play), "clip-trigger");
    g_object_set_data(G_OBJECT(play), "board-action", (gpointer)(intptr_t)BOARD_PLAY);
    g_object_set_data(G_OBJECT(play), "sound-id", (gpointer)(intptr_t)id);
    g_signal_connect(play, "clicked", G_CALLBACK(click_action), view);
    g_signal_connect_object(play, "button-press-event", G_CALLBACK(show_clip_menu), menu, 0);

    GtkWidget *state = gtk_label_new("");
    gtk_label_set_xalign(GTK_LABEL(state), 0);
    gtk_style_context_add_class(gtk_widget_get_style_context(state), "clip-state");
    g_object_set_data(G_OBJECT(slot), "clip-state", state);
    gtk_box_pack_start(GTK_BOX(slot), top, FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(slot), play, TRUE, TRUE, 0);
    gtk_box_pack_end(GTK_BOX(slot), state, FALSE, FALSE, 0);

    GList *children = gtk_container_get_children(GTK_CONTAINER(view->slots));
    gint pos = (gint)g_list_length(children) - 1;
    g_list_free(children);
    gtk_flow_box_insert(GTK_FLOW_BOX(view->slots), slot, MAX(pos, 0));
    gtk_widget_show_all(gtk_widget_get_parent(slot));
    if (id == view->focused_sound) view->restore_focus = play;
    return menu;
}

void board_show_slots(BoardView *view, int has_slots) {
    gtk_stack_set_visible_child_name(GTK_STACK(view->stack), has_slots ? "slots" : "empty");
    if (view->restore_focus) gtk_widget_grab_focus(view->restore_focus);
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

void board_status(BoardView *view, const char *message, int is_error) {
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
}

void board_transport(BoardView *view, const int64_t *active, size_t count, int can_pause, int can_stop, const char *pause_label, const char *playing_badge, const char *paused_badge) {
    gtk_widget_set_sensitive(view->stop, can_stop);
    gtk_widget_set_sensitive(view->pause, can_pause);
    gtk_button_set_label(GTK_BUTTON(view->pause), pause_label);
    GList *children = gtk_container_get_children(GTK_CONTAINER(view->slots));
    for (GList *item = children; item != NULL; item = item->next) {
        GtkWidget *fb_child = GTK_WIDGET(item->data);
        if (fb_child == view->ghost_slot) continue;
        GtkWidget *slot = gtk_bin_get_child(GTK_BIN(fb_child));
        int64_t id = (intptr_t)g_object_get_data(G_OBJECT(slot), "sound-id");
        GtkStyleContext *slot_style = gtk_widget_get_style_context(slot);
        gtk_style_context_remove_class(slot_style, "playing");
        gtk_style_context_remove_class(slot_style, "paused");
        GtkWidget *label = g_object_get_data(G_OBJECT(slot), "clip-state");
        const char *badge = "";
        for (size_t i = 0; i < count; i++) {
            if (active[i] == id || active[i] == -id) {
                gboolean paused = active[i] < 0;
                badge = paused ? paused_badge : playing_badge;
                gtk_style_context_add_class(slot_style, paused ? "paused" : "playing");
                break;
            }
        }
        gtk_label_set_text(GTK_LABEL(label), badge);
    }
    g_list_free(children);
}

void board_set_settings_state(BoardView *view, int global_enabled, const char *backend_mode,
    const char *sort_mode, const char *assets_dir, const char *backend_status) {
    view->global_enabled = global_enabled != 0;
    g_free(view->backend_mode);
    view->backend_mode = g_strdup(backend_mode ? backend_mode : "auto");
    g_free(view->sort_mode);
    view->sort_mode = g_strdup(sort_mode ? sort_mode : "manual");
    g_free(view->assets_dir);
    view->assets_dir = g_strdup(assets_dir ? assets_dir : "");
    g_free(view->backend_status);
    view->backend_status = g_strdup(backend_status ? backend_status : "");
    if (view->settings_dialog) {
        GtkComboBox *combo = g_object_get_data(G_OBJECT(view->settings_dialog), "sort-combo");
        g_signal_handlers_block_by_func(combo, G_CALLBACK(sort_changed), view);
        gtk_combo_box_set_active_id(combo, view->sort_mode);
        g_signal_handlers_unblock_by_func(combo, G_CALLBACK(sort_changed), view);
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

static GtkWidget *update_action(BoardView *view, GtkWidget *row, int action) {
    GtkWidget *button = gtk_button_new();
    g_object_set_data(G_OBJECT(button), "update-action", GINT_TO_POINTER(action));
    g_signal_connect(button, "clicked", G_CALLBACK(click_update), view);
    gtk_box_pack_end(GTK_BOX(row), button, FALSE, FALSE, 0);
    return button;
}

static void create_update_dialog(BoardView *view) {
    view->update_dialog = gtk_dialog_new();
    GtkWindow *window = GTK_WINDOW(view->update_dialog);
    gtk_window_set_transient_for(window, GTK_WINDOW(view->window));
    gtk_window_set_destroy_with_parent(window, TRUE);
    gtk_window_set_position(window, GTK_WIN_POS_CENTER_ON_PARENT);
    gtk_window_set_default_size(window, 500, -1);
    gtk_window_set_title(window, tr(view, "app_name"));
    gtk_style_context_add_class(gtk_widget_get_style_context(GTK_WIDGET(window)), "settings-dialog");
    gtk_style_context_add_class(gtk_widget_get_style_context(GTK_WIDGET(window)), "update-dialog");
    g_signal_connect(window, "delete-event", G_CALLBACK(close_update), view);
    GtkWidget *content = gtk_dialog_get_content_area(GTK_DIALOG(window));
    gtk_container_set_border_width(GTK_CONTAINER(content), 22);
    gtk_box_set_spacing(GTK_BOX(content), 14);
    GtkWidget *header = gtk_box_new(GTK_ORIENTATION_HORIZONTAL, 12);
    view->update_icon = gtk_label_new("↑");
    gtk_style_context_add_class(gtk_widget_get_style_context(view->update_icon), "update-icon");
    view->update_title = gtk_label_new(NULL);
    gtk_style_context_add_class(gtk_widget_get_style_context(view->update_title), "update-title");
    gtk_label_set_line_wrap(GTK_LABEL(view->update_title), TRUE);
    gtk_box_pack_start(GTK_BOX(header), view->update_icon, FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(header), view->update_title, FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(content), header, FALSE, FALSE, 0);
    view->update_progress = gtk_progress_bar_new();
    gtk_box_pack_start(GTK_BOX(content), view->update_progress, FALSE, FALSE, 0);
    view->update_body = gtk_label_new(NULL);
    gtk_label_set_xalign(GTK_LABEL(view->update_body), 0);
    gtk_label_set_line_wrap(GTK_LABEL(view->update_body), TRUE);
    gtk_box_pack_start(GTK_BOX(content), view->update_body, FALSE, FALSE, 0);
    GtkWidget *row = gtk_box_new(GTK_ORIENTATION_HORIZONTAL, 8);
    view->update_primary = update_action(view, row, 1);
    gtk_style_context_add_class(gtk_widget_get_style_context(view->update_primary), "primary");
    view->update_secondary = update_action(view, row, 2);
    view->update_skip = update_action(view, row, 3);
    gtk_box_set_child_packing(GTK_BOX(row), view->update_skip, FALSE, FALSE, 0, GTK_PACK_START);
    gtk_style_context_add_class(gtk_widget_get_style_context(view->update_skip), "link");
    gtk_box_pack_start(GTK_BOX(content), row, FALSE, FALSE, 0);
    gtk_widget_show_all(content);
}

static void set_update_action(GtkWidget *button, const char *label) {
    gtk_button_set_label(GTK_BUTTON(button), label);
    gtk_widget_set_visible(button, *label != '\0');
}

void board_update(BoardView *view, const char *settings_label, int highlight, int enabled, int open,
    int downloading, const char *title, const char *body, const char *primary, const char *secondary,
    const char *skip, const char *icon, double progress) {
    if (view->settings_dialog) {
        GtkWidget *button = g_object_get_data(G_OBJECT(view->settings_dialog), "update-button");
        GtkStyleContext *style = gtk_widget_get_style_context(button);
        gtk_button_set_label(GTK_BUTTON(button), settings_label);
        gtk_widget_set_sensitive(button, enabled);
        if (highlight) gtk_style_context_add_class(style, "primary");
        else gtk_style_context_remove_class(style, "primary");
    }
    if (!open) {
        if (view->update_dialog) gtk_widget_hide(view->update_dialog);
        return;
    }
    if (!view->update_dialog) create_update_dialog(view);
    gtk_label_set_text(GTK_LABEL(view->update_title), title);
    gtk_label_set_text(GTK_LABEL(view->update_body), body);
    gtk_label_set_text(GTK_LABEL(view->update_icon), icon);
    gtk_widget_set_visible(view->update_body, *body != '\0');
    gtk_progress_bar_set_fraction(GTK_PROGRESS_BAR(view->update_progress), progress);
    gtk_widget_set_visible(view->update_progress, downloading);
    set_update_action(view->update_primary, primary);
    set_update_action(view->update_secondary, secondary);
    set_update_action(view->update_skip, skip);
    gtk_widget_show(view->update_dialog);
}
