#ifndef SOUNDBOARD_VIEW_H
#define SOUNDBOARD_VIEW_H

#include <stdint.h>
#include <gtk/gtk.h>

typedef struct BoardView BoardView;

enum {
    BOARD_PLAY = 1,
    BOARD_STOP,
    BOARD_PAUSE,
    BOARD_OPEN_ASSETS
};

int board_init(const char *css, const char *app_name);
void board_start_error(const char *app_name, const char *close_label, const char *message);
BoardView *board_new(uintptr_t handle);
void board_free(BoardView *view);
int board_has_focus(BoardView *view);
void board_run(BoardView *view);
void board_retranslate(BoardView *view);
void board_quit(void);
void board_notify(BoardView *view);
void board_clear_slots(BoardView *view);
GtkWidget *board_add_slot(BoardView *view, int64_t id, const char *name, const char *shortcut_label);
void board_add_clip_action(BoardView *view, GtkWidget *menu, int64_t id, int action, const char *label, int enabled);
void board_open_bind(BoardView *view, int64_t id, int has_key);
void board_open_edit(BoardView *view, int64_t id, const char *name, const char *details, int level, int master, int limit, int start, int end, int in, int out, int loop);
void board_editor_audio(BoardView *view, int duration, const float *peaks, int count, const char *error);
void board_editor_error(BoardView *view, const char *message);
void board_editor_preview(BoardView *view, int active);
void board_add_volume_row(GtkWidget *dialog, int64_t id, const char *name, int level);
void board_show_slots(BoardView *view, int has_slots);
void board_scroll_to_last(BoardView *view);
void board_status(BoardView *view, const char *message, int is_error);
void board_transport(BoardView *view, const int64_t *active, size_t count, int can_pause, int can_stop, const char *pause_label, const char *playing_badge, const char *paused_badge);
void board_set_settings_state(BoardView *view, int global_enabled, const char *backend_mode,
    const char *sort_mode, const char *assets_dir, const char *backend_status);
void board_set_last_key(BoardView *view, const char *label);
void board_set_app_info(BoardView *view, const char *version, const char *repo_url);
void board_set_icon(BoardView *view, const void *png_data, int png_len);

void board_update(BoardView *view, const char *settings_label, int highlight, int enabled, int open,
    int downloading, const char *title, const char *body, const char *primary, const char *secondary,
    const char *skip, const char *icon, double progress);

#endif
