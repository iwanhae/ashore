#import "panel_internal.h"

static id gRightClickMonitor;

// The status item opens the panel on left click and a small menu with the
// engine actions on right click.
void ashoreShowContextMenu(void) {
	ashoreClosePanel();
	if (gItem == nil || gItem.button == nil) {
		return;
	}
	NSString *state = gPanel.model[@"state"] ?: @"stopped";
	BOOL running = [state isEqualToString:@"running"] || [state isEqualToString:@"starting"];
	NSMenu *menu = [[NSMenu alloc] init];
	if (running) {
		NSMenuItem *restart = [[NSMenuItem alloc] initWithTitle:@"Restart Engine"
								 action:@selector(restart:)
							  keyEquivalent:@""];
		restart.target = gPanel;
		[menu addItem:restart];
	}
	NSMenuItem *engine = [[NSMenuItem alloc] initWithTitle:running ? @"Stop Engine" : @"Start Engine"
						 action:@selector(startStop:)
						  keyEquivalent:@""];
	engine.target = gPanel;
	[menu addItem:engine];
	[menu addItem:[NSMenuItem separatorItem]];
	NSMenuItem *quit = [[NSMenuItem alloc] initWithTitle:@"Quit Ashore" action:@selector(quit:) keyEquivalent:@""];
	quit.target = gPanel;
	[menu addItem:quit];
	gItem.button.highlighted = YES;
	[NSMenu popUpContextMenu:menu withEvent:[NSApp currentEvent] forView:gItem.button];
	gItem.button.highlighted = NO;
}

void ashoreWatchStatusItemRightClicks(void) {
	if (gRightClickMonitor != nil) {
		[NSEvent removeMonitor:gRightClickMonitor];
		gRightClickMonitor = nil;
	}
	gRightClickMonitor = [NSEvent addLocalMonitorForEventsMatchingMask:NSEventMaskRightMouseUp
								   handler:^NSEvent *(NSEvent *event) {
			if (event.window == gItem.button.window) {
				NSRect bounds = [gItem.button convertRect:gItem.button.bounds toView:nil];
				if (NSPointInRect(event.locationInWindow, bounds)) {
					ashoreShowContextMenu();
					return nil;
				}
			}
			return event;
	      }];
}
