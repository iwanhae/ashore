#pragma once

// AshoreMenuInit prepares the status item. AshoreMenuRun runs the AppKit loop.
void AshoreMenuInit(void);
void AshoreMenuRun(void);
void AshoreMenuStop(void);
void AshoreMenuApply(const char *json);

// Previews write PNGs of the panel and the menu-bar image. dark is 0 or 1.
int AshoreMenuRenderPNG(const char *json, const char *path, int dark);
int AshoreMenuRenderBarPNG(const char *json, const char *path);

extern void ashoreOnStart(void);
extern void ashoreOnStop(void);
extern void ashoreOnRestart(void);
extern void ashoreOnQuit(void);
