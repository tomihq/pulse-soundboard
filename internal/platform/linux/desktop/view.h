#ifndef SOUNDBOARD_VIEW_H
#define SOUNDBOARD_VIEW_H

#include <stdint.h>

typedef struct BoardView BoardView;

enum {
    BOARD_PLAY = 1,
    BOARD_STOP,
    BOARD_REMOVE,
    BOARD_MOVE_LEFT,
    BOARD_MOVE_RIGHT,
    BOARD_OPEN_ASSETS,
    BOARD_DUPLICATE,
    BOARD_OPEN_SOUND
};

int board_init(const char *css);
void board_start_error(const char *message);
BoardView *board_new(uintptr_t handle);
void board_free(BoardView *view);
void board_run(BoardView *view);
void board_quit(void);
void board_notify(BoardView *view);
void board_clear_slots(BoardView *view);
void board_add_slot(BoardView *view, int64_t id, const char *name, const char *shortcut_label,
    int clip_volume, int effective_volume);
void board_show_slots(BoardView *view, int has_slots);
void board_scroll_to_last(BoardView *view);
void board_status(BoardView *view, int64_t active, const char *message, int is_error);
void board_set_settings_state(BoardView *view, int global_enabled, const char *backend_mode,
    const char *sort_mode, const char *assets_dir, const char *backend_status,
    int master_volume, const char *playback_mode, const char *stop_hotkey,
    int limiter, int max_sounds);
void board_set_last_key(BoardView *view, const char *label);
void board_set_app_info(BoardView *view, const char *version, const char *repo_url);
void board_set_icon(BoardView *view, const void *png_data, int png_len);

#endif
