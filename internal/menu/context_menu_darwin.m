#import "panel_internal.h"

static id gRightClickMonitor;
static NSDictionary *gDockerContext;

@interface AshorePanel (ContextMenu)
- (void)openEngineLog:(id)sender;
- (void)openConfig:(id)sender;
- (void)revealStateFolder:(id)sender;
- (void)copyDockerHost:(id)sender;
- (void)useDockerContext:(id)sender;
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

- (void)useDockerContext:(id)sender {
	(void)sender;
	ashoreOnUseContext();
}

@end

static NSMenuItem *contextMenuItem(NSString *title, SEL action) {
	NSMenuItem *item = [[NSMenuItem alloc] initWithTitle:title action:action keyEquivalent:@""];
	item.target = gPanel;
	return item;
}

static NSMenuItem *disabledMenuItem(NSString *title) {
	NSMenuItem *item = [[NSMenuItem alloc] initWithTitle:title action:NULL keyEquivalent:@""];
	item.enabled = NO;
	return item;
}

void AshoreMenuApplyContext(const char *json) {
	if (json == NULL) {
		return;
	}
	@autoreleasepool {
		NSString *s = [NSString stringWithUTF8String:json];
		if (s == nil) {
			return;
		}
		dispatch_async(dispatch_get_main_queue(), ^{
			NSData *data = [s dataUsingEncoding:NSUTF8StringEncoding];
			if (data == nil) {
				return;
			}
			id obj = [NSJSONSerialization JSONObjectWithData:data options:0 error:nil];
			if ([obj isKindOfClass:[NSDictionary class]]) {
				gDockerContext = obj;
			}
		});
	}
}

static void addDockerContextMenuItems(NSMenu *menu) {
	if (gDockerContext == nil) {
		[menu addItem:disabledMenuItem(@"Docker Context: checking…")];
		return;
	}
	id availableObj = gDockerContext[@"available"];
	BOOL available = [availableObj isKindOfClass:[NSNumber class]] && [availableObj boolValue];
	if (!available) {
		[menu addItem:disabledMenuItem(@"Docker CLI not found")];
		return;
	}
	id isAshoreObj = gDockerContext[@"isAshore"];
	BOOL isAshore = [isAshoreObj isKindOfClass:[NSNumber class]] && [isAshoreObj boolValue];
	id hostOverrideObj = gDockerContext[@"hostOverride"];
	NSString *hostOverride = [hostOverrideObj isKindOfClass:[NSString class]] ? hostOverrideObj : @"";
	if (isAshore) {
		NSString *title = hostOverride.length > 0
			? @"Docker Context: ashore ✓ (DOCKER_HOST set)"
			: @"Docker Context: ashore ✓";
		[menu addItem:disabledMenuItem(title)];
		return;
	}
	id activeObj = gDockerContext[@"active"];
	NSString *active = [activeObj isKindOfClass:[NSString class]] ? activeObj : @"";
	NSString *title = (active.length > 0 && ![active isEqualToString:@"ashore"])
		? [NSString stringWithFormat:@"Use \"ashore\" Context (current: %@)", active]
		: @"Use \"ashore\" Docker Context";
	[menu addItem:contextMenuItem(title, @selector(useDockerContext:))];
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
	addDockerContextMenuItems(menu);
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
