#import "panel_internal.h"

AshorePanel *gPanel;
NSStatusItem *gItem;
NSPanel *gWindow;
static id gLocalMonitor;
static id gGlobalMonitor;
static NSInteger gPopupMenuDepth;

void ashoreBeginPopupMenu(void) {
	gPopupMenuDepth++;
}

void ashoreEndPopupMenu(void) {
	if (gPopupMenuDepth > 0) {
		gPopupMenuDepth--;
	}
}

void ashoreEnsureApp(void) {
	[NSApplication sharedApplication];
	[NSApp setActivationPolicy:NSApplicationActivationPolicyAccessory];
}

void ashoreClosePanel(void) {
	[gWindow orderOut:nil];
	gItem.button.highlighted = NO;
	if (gLocalMonitor != nil) {
		[NSEvent removeMonitor:gLocalMonitor];
		gLocalMonitor = nil;
	}
	if (gGlobalMonitor != nil) {
		[NSEvent removeMonitor:gGlobalMonitor];
		gGlobalMonitor = nil;
	}
}

void ashorePlaceWindow(void) {
	if (gItem == nil || gItem.button == nil || gItem.button.window == nil || gPanel == nil || gWindow == nil) {
		return;
	}
	NSRect button = [gItem.button.window convertRectToScreen:[gItem.button convertRect:gItem.button.bounds toView:nil]];
	NSSize size = gPanel.frame.size;
	CGFloat x = NSMidX(button) - size.width / 2;
	CGFloat y = NSMinY(button) - size.height - 6;
	NSScreen *screen = gItem.button.window.screen ?: [NSScreen mainScreen];
	NSRect vis = screen.visibleFrame;
	if (x < NSMinX(vis) + 4) {
		x = NSMinX(vis) + 4;
	}
	if (x + size.width > NSMaxX(vis) - 4) {
		x = NSMaxX(vis) - 4 - size.width;
	}
	if (y < NSMinY(vis) + 4) {
		y = NSMinY(vis) + 4;
	}
	[gWindow setFrame:NSMakeRect(x, y, size.width, size.height) display:YES];
	[gWindow invalidateShadow];
}

static void watchOutsideClicks(void) {
	if (gLocalMonitor != nil) {
		[NSEvent removeMonitor:gLocalMonitor];
		gLocalMonitor = nil;
	}
	if (gGlobalMonitor != nil) {
		[NSEvent removeMonitor:gGlobalMonitor];
		gGlobalMonitor = nil;
	}
	gLocalMonitor = [NSEvent addLocalMonitorForEventsMatchingMask:NSEventMaskLeftMouseDown | NSEventMaskRightMouseDown
							      handler:^NSEvent *(NSEvent *event) {
								if (gPopupMenuDepth > 0) {
									return event;
								}
								if (event.window == gWindow || event.window == gItem.button.window) {
									return event;
								}
								ashoreClosePanel();
								return event;
							      }];
	gGlobalMonitor = [NSEvent addGlobalMonitorForEventsMatchingMask:NSEventMaskLeftMouseDown | NSEventMaskRightMouseDown
								 handler:^(NSEvent *event) {
								   (void)event;
								   if (gPopupMenuDepth > 0) {
									   return;
								   }
								   ashoreClosePanel();
								 }];
}

void ashoreShowPanel(void) {
	if (gWindow == nil) {
		gWindow = [[NSPanel alloc] initWithContentRect:gPanel.frame
						       styleMask:NSWindowStyleMaskBorderless | NSWindowStyleMaskNonactivatingPanel
							 backing:NSBackingStoreBuffered
							   defer:NO];
		gWindow.level = NSPopUpMenuWindowLevel;
		gWindow.opaque = NO;
		gWindow.backgroundColor = NSColor.clearColor;
		// The clear glass shows the desktop through, so the panel locks to
		// dark appearance: white text and dark-mode chart colors stay
		// legible regardless of what is behind it.
		gWindow.appearance = [NSAppearance appearanceNamed:NSAppearanceNameDarkAqua];
		gWindow.hasShadow = YES;
		gWindow.movable = NO;
		gWindow.hidesOnDeactivate = NO;
		gWindow.collectionBehavior = NSWindowCollectionBehaviorCanJoinAllSpaces | NSWindowCollectionBehaviorFullScreenAuxiliary | NSWindowCollectionBehaviorTransient;
		gWindow.contentView = gPanel;
	}
	[gPanel autoSelectTabIfNeeded];
	ashorePlaceWindow();
	gItem.button.highlighted = YES;
	[gWindow orderFrontRegardless];
	dispatch_async(dispatch_get_main_queue(), ^{
		if (gWindow.visible && gLocalMonitor == nil) {
			watchOutsideClicks();
		}
	});
}

static void applyOnMain(NSString *json) {
	if (gPanel == nil) {
		gPanel = [[AshorePanel alloc] initWithFrame:NSMakeRect(0, 0, kWidth, 80)];
	}
	[gPanel applyJSONString:json];
	if (gWindow.visible) {
		ashorePlaceWindow();
	}
	if (gItem != nil) {
		gItem.button.image = [gPanel barImage];
	}
}

static void applyK8sPanelOnMain(NSString *json) {
	if (gPanel == nil) {
		gPanel = [[AshorePanel alloc] initWithFrame:NSMakeRect(0, 0, kWidth, 80)];
	}
	[gPanel applyK8sPanelJSONString:json];
	if (gWindow.visible) {
		ashorePlaceWindow();
	}
	if (gItem != nil) {
		gItem.button.image = [gPanel barImage];
	}
}

@interface AshoreToggle : NSObject
- (void)toggle:(id)sender;
@end

@implementation AshoreToggle
- (void)toggle:(id)sender {
	(void)sender;
	if (gWindow.visible) {
		ashoreClosePanel();
		return;
	}
	ashoreShowPanel();
}
@end

static AshoreToggle *gToggle;

void AshoreMenuInit(void) {
	@autoreleasepool {
		ashoreEnsureApp();
		if (gPanel == nil) {
			gPanel = [[AshorePanel alloc] initWithFrame:NSMakeRect(0, 0, kWidth, 80)];
		}
		gItem = [[NSStatusBar systemStatusBar] statusItemWithLength:NSVariableStatusItemLength];
		gItem.button.imagePosition = NSImageOnly;
		gItem.button.image = [gPanel barImage];
		gItem.button.toolTip = @"Ashore";
		gToggle = [[AshoreToggle alloc] init];
		gItem.button.target = gToggle;
		gItem.button.action = @selector(toggle:);
		ashoreWatchStatusItemRightClicks();
		ashoreWatchPowerNotifications();
	}
}

void AshoreMenuRun(void) {
	@autoreleasepool {
		[NSApp run];
	}
}

void AshoreMenuStop(void) {
	@autoreleasepool {
		dispatch_async(dispatch_get_main_queue(), ^{
			[NSApp terminate:nil];
		});
	}
}

void AshoreMenuApply(const char *json) {
	if (json == NULL) {
		return;
	}
	@autoreleasepool {
		NSString *s = [NSString stringWithUTF8String:json];
		if (s == nil) {
			return;
		}
		dispatch_async(dispatch_get_main_queue(), ^{
			applyOnMain(s);
		});
	}
}

void AshoreMenuApplyK8sPanel(const char *json) {
	if (json == NULL) {
		return;
	}
	@autoreleasepool {
		NSString *s = [NSString stringWithUTF8String:json];
		if (s == nil) {
			return;
		}
		dispatch_async(dispatch_get_main_queue(), ^{
			applyK8sPanelOnMain(s);
		});
	}
}
