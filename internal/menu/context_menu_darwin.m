#import "panel_internal.h"

static id gRightClickMonitor;

@interface AshorePanel (ContextMenu)
- (void)openEngineLog:(id)sender;
- (void)openConfig:(id)sender;
- (void)revealStateFolder:(id)sender;
- (void)copyDockerHost:(id)sender;
@end

@implementation AshorePanel (ContextMenu)

- (void)openEngineLog:(id)sender {
	(void)sender;
	ashoreOnOpenEngineLog();
}

- (void)openConfig:(id)sender {
	(void)sender;
	ashoreOnOpenConfig();
}

- (void)revealStateFolder:(id)sender {
	(void)sender;
	ashoreOnRevealStateFolder();
}

- (void)copyDockerHost:(id)sender {
	(void)sender;
	ashoreOnCopyDockerHost();
}

@end

static NSMenuItem *contextMenuItem(NSString *title, SEL action) {
	NSMenuItem *item = [[NSMenuItem alloc] initWithTitle:title action:action keyEquivalent:@""];
	item.target = gPanel;
	return item;
}

void AshoreMenuOpenPath(const char *path) {
	if (path == NULL) {
		return;
	}
	@autoreleasepool {
		NSString *s = [NSString stringWithUTF8String:path];
		if (s == nil || s.length == 0) {
			return;
		}
		dispatch_async(dispatch_get_main_queue(), ^{
			NSURL *url = [NSURL fileURLWithPath:s];
			[[NSWorkspace sharedWorkspace] openURL:url];
		});
	}
}

void AshoreMenuRevealPath(const char *path) {
	if (path == NULL) {
		return;
	}
	@autoreleasepool {
		NSString *s = [NSString stringWithUTF8String:path];
		if (s == nil || s.length == 0) {
			return;
		}
		dispatch_async(dispatch_get_main_queue(), ^{
			NSURL *url = [NSURL fileURLWithPath:s];
			[[NSWorkspace sharedWorkspace] activateFileViewerSelectingURLs:@[url]];
		});
	}
}

void AshoreMenuCopyString(const char *text) {
	if (text == NULL) {
		return;
	}
	@autoreleasepool {
		NSString *s = [NSString stringWithUTF8String:text];
		if (s == nil) {
			return;
		}
		dispatch_async(dispatch_get_main_queue(), ^{
			NSPasteboard *pb = [NSPasteboard generalPasteboard];
			[pb clearContents];
			[pb setString:s forType:NSPasteboardTypeString];
		});
	}
}

// The status item opens the panel on left click and a menu with engine and
// quick-access actions on right click.
void ashoreShowContextMenu(void) {
	ashoreClosePanel();
	if (gItem == nil || gItem.button == nil) {
		return;
	}
	NSString *state = gPanel.model[@"state"] ?: @"stopped";
	BOOL running = [state isEqualToString:@"running"] || [state isEqualToString:@"starting"];
	NSMenu *menu = [[NSMenu alloc] init];
	if (running) {
		[menu addItem:contextMenuItem(@"Restart Engine", @selector(restart:))];
	}
	[menu addItem:contextMenuItem(running ? @"Stop Engine" : @"Start Engine", @selector(startStop:))];
	[menu addItem:[NSMenuItem separatorItem]];
	[menu addItem:contextMenuItem(@"Open Engine Log", @selector(openEngineLog:))];
	[menu addItem:contextMenuItem(@"Open Config", @selector(openConfig:))];
	[menu addItem:contextMenuItem(@"Reveal State Folder", @selector(revealStateFolder:))];
	[menu addItem:contextMenuItem(@"Copy DOCKER_HOST", @selector(copyDockerHost:))];
	[menu addItem:[NSMenuItem separatorItem]];
	[menu addItem:contextMenuItem(@"Quit Ashore", @selector(quit:))];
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
