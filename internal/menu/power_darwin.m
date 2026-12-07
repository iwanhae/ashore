#import "panel_internal.h"

static id gWillSleepObserver;
static id gDidWakeObserver;
static id gWillPowerOffObserver;

// Subscribe once to macOS sleep, wake, and power-off notifications so Go can
// pause stats polling across sleep and gracefully stop dockerd before shutdown.
void ashoreWatchPowerNotifications(void) {
	NSNotificationCenter *nc = [[NSWorkspace sharedWorkspace] notificationCenter];
	if (gWillSleepObserver == nil) {
		gWillSleepObserver = [nc addObserverForName:NSWorkspaceWillSleepNotification
						     object:nil
						      queue:nil
						 usingBlock:^(NSNotification *note) {
							 (void)note;
							 ashoreOnWillSleep();
						 }];
	}
	if (gDidWakeObserver == nil) {
		gDidWakeObserver = [nc addObserverForName:NSWorkspaceDidWakeNotification
						   object:nil
						    queue:nil
					       usingBlock:^(NSNotification *note) {
						       (void)note;
						       ashoreOnDidWake();
					       }];
	}
	if (gWillPowerOffObserver == nil) {
		gWillPowerOffObserver = [nc addObserverForName:NSWorkspaceWillPowerOffNotification
							object:nil
							 queue:nil
						    usingBlock:^(NSNotification *note) {
							    (void)note;
							    ashoreOnWillPowerOff();
						    }];
	}
}
