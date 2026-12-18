#import "panel_internal.h"

static id gRightClickMonitor;
static NSDictionary *gDockerContext;
static NSDictionary *gK8sStatus;

@interface AshorePanel (ContextMenu)
- (void)openEngineLog:(id)sender;
- (void)openConfig:(id)sender;
- (void)revealStateFolder:(id)sender;
- (void)copyDockerHost:(id)sender;
- (void)useDockerContext:(id)sender;
- (void)k8sStart:(id)sender;
- (void)k8sStop:(id)sender;
- (void)k8sRestart:(id)sender;
- (void)useKubeContext:(id)sender;
- (void)openK8sLog:(id)sender;
- (void)copyKubeconfig:(id)sender;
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

- (void)k8sStart:(id)sender {
	(void)sender;
	ashoreOnK8sStart();
}

- (void)k8sStop:(id)sender {
	(void)sender;
	ashoreOnK8sStop();
}

- (void)k8sRestart:(id)sender {
	(void)sender;
	ashoreOnK8sRestart();
}

- (void)useKubeContext:(id)sender {
	(void)sender;
	ashoreOnUseKubeContext();
}

- (void)openK8sLog:(id)sender {
	(void)sender;
	ashoreOnOpenK8sLog();
}

- (void)copyKubeconfig:(id)sender {
	(void)sender;
	ashoreOnCopyKubeconfig();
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

static NSString *stateDisplayLabel(NSString *state) {
	if ([state isEqualToString:@"running"]) {
		return @"Running";
	}
	if ([state isEqualToString:@"starting"]) {
		return @"Starting…";
	}
	return @"Stopped";
}

static NSMenuItem *sectionHeaderItem(NSString *title) {
	if (@available(macOS 14.0, *)) {
		return [NSMenuItem sectionHeaderWithTitle:title];
	}
	return disabledMenuItem(title);
}

static void addDockerContextMenuItems(NSMenu *menu) {
	if (gDockerContext == nil) {
		[menu addItem:disabledMenuItem(@"Context: checking…")];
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
			? @"Context: ashore ✓ (DOCKER_HOST set)"
			: @"Context: ashore ✓";
		[menu addItem:disabledMenuItem(title)];
		return;
	}
	id activeObj = gDockerContext[@"active"];
	NSString *active = [activeObj isKindOfClass:[NSString class]] ? activeObj : @"";
	NSString *title = (active.length > 0 && ![active isEqualToString:@"ashore"])
		? [NSString stringWithFormat:@"Use \"ashore\" Context (current: %@)", active]
		: @"Use \"ashore\" Context";
	[menu addItem:contextMenuItem(title, @selector(useDockerContext:))];
}

void AshoreMenuApplyK8s(const char *json) {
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
				gK8sStatus = obj;
			}
		});
	}
}

static void addK8sMenuItems(NSMenu *menu) {
	NSString *state = @"stopped";
	if (gK8sStatus != nil && [gK8sStatus[@"state"] isKindOfClass:[NSString class]]) {
		state = gK8sStatus[@"state"];
	} else if (gPanel.k8sModel != nil && [gPanel.k8sModel[@"state"] isKindOfClass:[NSString class]]) {
		state = gPanel.k8sModel[@"state"];
	}
	BOOL running = [state isEqualToString:@"running"] || [state isEqualToString:@"starting"];
	NSString *header = gK8sStatus == nil && gPanel.k8sModel == nil
		? @"Kubernetes"
		: [NSString stringWithFormat:@"Kubernetes — %@", stateDisplayLabel(state)];
	[menu addItem:sectionHeaderItem(header)];

	if (running) {
		[menu addItem:contextMenuItem(@"Restart Kubernetes", @selector(k8sRestart:))];
		[menu addItem:contextMenuItem(@"Stop Kubernetes", @selector(k8sStop:))];
	} else {
		[menu addItem:contextMenuItem(@"Start Kubernetes", @selector(k8sStart:))];
	}

	if (gK8sStatus == nil) {
		[menu addItem:disabledMenuItem(@"Context: checking…")];
		return;
	}

	id kubectlObj = gK8sStatus[@"kubectlAvailable"];
	BOOL kubectlAvailable = [kubectlObj isKindOfClass:[NSNumber class]] && [kubectlObj boolValue];
	if (!kubectlAvailable) {
		[menu addItem:disabledMenuItem(@"kubectl not found")];
		return;
	}
	id isAshoreObj = gK8sStatus[@"contextIsAshore"];
	BOOL isAshore = [isAshoreObj isKindOfClass:[NSNumber class]] && [isAshoreObj boolValue];
	id kcEnvObj = gK8sStatus[@"kubeconfigEnv"];
	NSString *kcEnv = [kcEnvObj isKindOfClass:[NSString class]] ? kcEnvObj : @"";
	if (isAshore) {
		NSString *title = kcEnv.length > 0
			? @"Context: ashore ✓ (KUBECONFIG set)"
			: @"Context: ashore ✓";
		[menu addItem:disabledMenuItem(title)];
		return;
	}
	id activeObj = gK8sStatus[@"activeContext"];
	NSString *active = [activeObj isKindOfClass:[NSString class]] ? activeObj : @"";
	NSString *title = (active.length > 0 && ![active isEqualToString:@"ashore"])
		? [NSString stringWithFormat:@"Use \"ashore\" Context (current: %@)", active]
		: @"Use \"ashore\" Context";
	[menu addItem:contextMenuItem(title, @selector(useKubeContext:))];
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

// The status item opens the panel on left click and a structured menu for
// Docker, Kubernetes, and quick-access utilities on right click.
void ashoreShowContextMenu(void) {
	ashoreClosePanel();
	if (gItem == nil || gItem.button == nil) {
		return;
	}
	NSString *dockerState = gPanel.model[@"state"] ?: @"stopped";
	BOOL dockerRunning = [dockerState isEqualToString:@"running"] || [dockerState isEqualToString:@"starting"];

	NSMenu *menu = [[NSMenu alloc] init];

	// Docker section
	[menu addItem:sectionHeaderItem([NSString stringWithFormat:@"Docker — %@", stateDisplayLabel(dockerState)])];
	if (dockerRunning) {
		[menu addItem:contextMenuItem(@"Restart Docker", @selector(restart:))];
	}
	[menu addItem:contextMenuItem(dockerRunning ? @"Stop Docker" : @"Start Docker", @selector(startStop:))];
	addDockerContextMenuItems(menu);

	[menu addItem:[NSMenuItem separatorItem]];

	// Kubernetes section
	addK8sMenuItems(menu);

	[menu addItem:[NSMenuItem separatorItem]];

	// Logs & Config submenu
	NSMenu *logsMenu = [[NSMenu alloc] init];
	[logsMenu addItem:contextMenuItem(@"Open Docker Log", @selector(openEngineLog:))];
	[logsMenu addItem:contextMenuItem(@"Open Kubernetes Log", @selector(openK8sLog:))];
	[logsMenu addItem:[NSMenuItem separatorItem]];
	[logsMenu addItem:contextMenuItem(@"Open Config", @selector(openConfig:))];
	[logsMenu addItem:contextMenuItem(@"Reveal State Folder", @selector(revealStateFolder:))];
	NSMenuItem *logsItem = [[NSMenuItem alloc] initWithTitle:@"Logs & Config" action:NULL keyEquivalent:@""];
	logsItem.submenu = logsMenu;
	[menu addItem:logsItem];

	// Copy Environment submenu
	NSMenu *envMenu = [[NSMenu alloc] init];
	[envMenu addItem:contextMenuItem(@"Copy DOCKER_HOST", @selector(copyDockerHost:))];
	[envMenu addItem:contextMenuItem(@"Copy KUBECONFIG", @selector(copyKubeconfig:))];
	NSMenuItem *envItem = [[NSMenuItem alloc] initWithTitle:@"Copy Environment" action:NULL keyEquivalent:@""];
	envItem.submenu = envMenu;
	[menu addItem:envItem];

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
