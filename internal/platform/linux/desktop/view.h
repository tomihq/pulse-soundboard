#ifndef SOUNDBOARD_VIEW_H
#define SOUNDBOARD_VIEW_H

#include <stdint.h>

typedef struct BoardView BoardView;

enum {
    BOARD_IMPORT = 1,
    BOARD_BIND,
    BOARD_PLAY,
    BOARD_STOP
};

int board_init(const char *css);
void board_start_error(const char *message);
BoardView *board_new(uintptr_t handle);
void board_free(BoardView *view);
void board_run(BoardView *view);
void board_quit(void);
void board_notify(BoardView *view);
void board_clear_slots(BoardView *view);
void board_add_slot(BoardView *view, int64_t id, const char *name, const char *shortcut);
void board_show_slots(BoardView *view, int has_slots);
void board_status(BoardView *view, int64_t active, const char *message, int is_error);

#endif
