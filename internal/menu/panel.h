#pragma once

// AshoreMenuInit prepares the status item. AshoreMenuRun runs the AppKit loop.
void AshoreMenuInit(void);
void AshoreMenuRun(void);
void AshoreMenuStop(void);
void AshoreMenuApply(const char *json);
void AshoreMenuApplyContext(const char *json);
void AshoreMenuOpenPath(const char *path);
void AshoreMenuRevealPath(const char *path);
void AshoreMenuCopyString(const char *text);

// Previews write PNGs of the panel and the menu-bar image. dark is 0 or 1.
int AshoreMenuRenderPNG(const char *json, const char *path, int dark);
int AshoreMenuRenderBarPNG(const char *json, const char *path);

extern void ashoreOnStart(void);
extern void ashoreOnStop(void);
extern void ashoreOnRestart(void);
extern void ashoreOnQuit(void);
extern void ashoreOnOpenEngineLog(void);
extern void ashoreOnOpenConfig(void);
extern void ashoreOnRevealStateFolder(void);
extern void ashoreOnCopyDockerHost(void);
extern void ashoreOnWillSleep(void);
extern void ashoreOnDidWake(void);
extern void ashoreOnWillPowerOff(void);
extern void ashoreOnUseContext(void);

extern void ashoreOnContainerStop(const char *id);
extern void ashoreOnContainerRestart(const char *id);
extern void ashoreOnContainerLogs(const char *id);
extern void ashoreOnContainerShell(const char *id);
