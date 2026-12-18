#import "panel_internal.h"

static const CGFloat kPodDotSize = 6.0;
static const CGFloat kPodBadgePadX = 5.0;
static const CGFloat kPodBadgeRadius = 4.0;

@interface AshorePodMenuTarget : NSObject
@property(nonatomic, copy) NSString *namespaceName;
@property(nonatomic, copy) NSString *podName;
@end

@implementation AshorePodMenuTarget

- (void)openLogs:(id)sender {
	(void)sender;
	if (self.namespaceName.length == 0 || self.podName.length == 0) {
		return;
	}
	ashoreOnPodLogs(self.namespaceName.UTF8String, self.podName.UTF8String);
	ashoreClosePanel();
}

- (void)openShell:(id)sender {
	(void)sender;
	if (self.namespaceName.length == 0 || self.podName.length == 0) {
		return;
	}
	ashoreOnPodShell(self.namespaceName.UTF8String, self.podName.UTF8String);
	ashoreClosePanel();
}

- (void)deletePod:(id)sender {
	(void)sender;
	if (self.namespaceName.length == 0 || self.podName.length == 0) {
		return;
	}
	ashoreOnPodDelete(self.namespaceName.UTF8String, self.podName.UTF8String);
}

- (void)copyName:(id)sender {
	(void)sender;
	if (self.podName.length == 0) {
		return;
	}
	NSPasteboard *pb = [NSPasteboard generalPasteboard];
	[pb clearContents];
	[pb setString:self.podName forType:NSPasteboardTypeString];
}

@end

@interface AshoreServiceMenuTarget : NSObject
@property(nonatomic, copy) NSString *address;
@property(nonatomic, copy) NSString *urlString;
@end

@implementation AshoreServiceMenuTarget

- (void)openInBrowser:(id)sender {
	(void)sender;
	if (self.urlString.length == 0) {
		return;
	}
	NSURL *u = [NSURL URLWithString:self.urlString];
	if (u != nil) {
		[[NSWorkspace sharedWorkspace] openURL:u];
		ashoreClosePanel();
	}
}

- (void)copyAddress:(id)sender {
	(void)sender;
	if (self.address.length == 0) {
		return;
	}
	NSPasteboard *pb = [NSPasteboard generalPasteboard];
	[pb clearContents];
	[pb setString:self.address forType:NSPasteboardTypeString];
}

- (void)copyURL:(id)sender {
	(void)sender;
	if (self.urlString.length == 0) {
		return;
	}
	NSPasteboard *pb = [NSPasteboard generalPasteboard];
	[pb clearContents];
	[pb setString:self.urlString forType:NSPasteboardTypeString];
}

- (void)copyEnableCmd:(id)sender {
	(void)sender;
	NSPasteboard *pb = [NSPasteboard generalPasteboard];
	[pb clearContents];
	[pb setString:@"ashore k8s net enable" forType:NSPasteboardTypeString];
}

@end

static NSColor *podHealthColor(NSString *health) {
	if ([health isEqualToString:@"ok"]) {
		return NSColor.systemGreenColor;
	}
	if ([health isEqualToString:@"warn"]) {
		return NSColor.systemOrangeColor;
	}
	if ([health isEqualToString:@"err"]) {
		return NSColor.systemRedColor;
	}
	return NSColor.tertiaryLabelColor;
}

static NSColor *podStatusTextColor(NSString *health) {
	if ([health isEqualToString:@"warn"]) {
		return NSColor.systemOrangeColor;
	}
	if ([health isEqualToString:@"err"]) {
		return NSColor.systemRedColor;
	}
	return NSColor.secondaryLabelColor;
}

@interface AshorePodsView () <NSMenuDelegate> {
	NSArray *_services;
	BOOL _netEnabled;
	NSArray<NSDictionary *> *_visibleServices;
	NSMutableArray<NSValue *> *_serviceRects;
	NSRect _netHintRect;
	NSInteger _hoveredService;
	BOOL _hoveredNetHint;
	NSArray *_pods;
	NSArray<NSDictionary *> *_userPods;
	NSArray<NSDictionary *> *_systemPods;
	BOOL _showSystem;
	NSTrackingArea *_trackingArea;
	NSRect _toggleRect;
	NSMutableArray<NSValue *> *_podRects;
	NSMutableArray<NSDictionary *> *_visiblePods;
	NSInteger _hoveredPod;
	BOOL _hoveredToggle;
	BOOL _contextMenuOpen;
	id _menuTarget;
}
@end

@implementation AshorePodsView

- (instancetype)initWithFrame:(NSRect)frame {
	self = [super initWithFrame:frame];
	if (self != nil) {
		_hoveredService = -1;
		_hoveredPod = -1;
		_serviceRects = [NSMutableArray array];
		_podRects = [NSMutableArray array];
		_visiblePods = [NSMutableArray array];
	}
	return self;
}

- (BOOL)isFlipped { return YES; }

- (BOOL)acceptsFirstMouse:(NSEvent *)event {
	(void)event;
	return YES;
}

- (BOOL)dark { return isDark(self.effectiveAppearance); }

- (NSArray *)services { return _services; }

- (void)setServices:(NSArray *)services {
	_services = services;
	[self rebuildPartitions];
	[self setNeedsDisplay:YES];
}

- (BOOL)netEnabled { return _netEnabled; }

- (void)setNetEnabled:(BOOL)netEnabled {
	_netEnabled = netEnabled;
	[self rebuildPartitions];
	[self setNeedsDisplay:YES];
}

- (NSArray *)pods { return _pods; }

- (void)setPods:(NSArray *)pods {
	_pods = pods;
	[self rebuildPartitions];
	[self setNeedsDisplay:YES];
}

- (BOOL)showSystem { return _showSystem; }

- (void)setShowSystem:(BOOL)showSystem {
	_showSystem = showSystem;
	[self rebuildPartitions];
	[self setNeedsDisplay:YES];
}

- (void)rebuildPartitions {
	NSMutableArray<NSDictionary *> *visSvc = [NSMutableArray array];
	if ([_services isKindOfClass:[NSArray class]]) {
		for (id item in _services) {
			if (![item isKindOfClass:[NSDictionary class]]) {
				continue;
			}
			id isSys = item[@"system"];
			if ([isSys isKindOfClass:[NSNumber class]] && [isSys boolValue]) {
				continue;
			}
			[visSvc addObject:item];
		}
	}
	_visibleServices = visSvc;

	NSMutableArray<NSDictionary *> *user = [NSMutableArray array];
	NSMutableArray<NSDictionary *> *sys = [NSMutableArray array];
	if ([_pods isKindOfClass:[NSArray class]]) {
		for (id item in _pods) {
			if (![item isKindOfClass:[NSDictionary class]]) {
				continue;
			}
			id isSys = item[@"system"];
			if ([isSys isKindOfClass:[NSNumber class]] && [isSys boolValue]) {
				[sys addObject:item];
			} else {
				[user addObject:item];
			}
		}
	}
	_userPods = user;
	_systemPods = sys;
	[_serviceRects removeAllObjects];
	[_podRects removeAllObjects];
	[_visiblePods removeAllObjects];
	_netHintRect = NSZeroRect;
	_toggleRect = NSZeroRect;

	CGFloat y = 0;
	if (_visibleServices.count > 0) {
		if (!_netEnabled) {
			_netHintRect = NSMakeRect(kWidth - kPad - 130, y, 130, kServiceHeaderRow);
		}
		y += kServiceHeaderRow;
		for (NSUInteger i = 0; i < _visibleServices.count; i++) {
			[_serviceRects addObject:[NSValue valueWithRect:NSMakeRect(0, y, kWidth, kServiceRow)]];
			y += kServiceRow;
		}
		y += kServiceSectionGap;
		y += kServiceHeaderRow;
	}
	for (NSDictionary *pod in _userPods) {
		[_podRects addObject:[NSValue valueWithRect:NSMakeRect(0, y, kWidth, kPodRow)]];
		[_visiblePods addObject:pod];
		y += kPodRow;
	}
	if (_userPods.count == 0 && _systemPods.count > 0) {
		y += kEmptyWorkloadsRow;
	}
	if (_systemPods.count > 0) {
		_toggleRect = NSMakeRect(0, y, kWidth, kSystemToggleRow);
		y += kSystemToggleRow;
		if (_showSystem) {
			for (NSDictionary *pod in _systemPods) {
				[_podRects addObject:[NSValue valueWithRect:NSMakeRect(0, y, kWidth, kPodRow)]];
				[_visiblePods addObject:pod];
				y += kPodRow;
			}
		}
	}
	if (_hoveredService >= (NSInteger)_visibleServices.count) {
		_hoveredService = -1;
	}
	if (_hoveredPod >= (NSInteger)_visiblePods.count) {
		_hoveredPod = -1;
	}
}

- (void)updateTrackingAreas {
	[super updateTrackingAreas];
	if (_trackingArea != nil) {
		[self removeTrackingArea:_trackingArea];
	}
	NSTrackingAreaOptions opts = NSTrackingMouseMoved | NSTrackingMouseEnteredAndExited | NSTrackingActiveAlways | NSTrackingInVisibleRect;
	_trackingArea = [[NSTrackingArea alloc] initWithRect:self.bounds options:opts owner:self userInfo:nil];
	[self addTrackingArea:_trackingArea];
}

- (void)resetCursorRects {
	[super resetCursorRects];
	if (!NSIsEmptyRect(_netHintRect)) {
		[self addCursorRect:_netHintRect cursor:[NSCursor pointingHandCursor]];
	}
	for (NSValue *v in _serviceRects) {
		[self addCursorRect:v.rectValue cursor:[NSCursor pointingHandCursor]];
	}
	if (!NSIsEmptyRect(_toggleRect)) {
		[self addCursorRect:_toggleRect cursor:[NSCursor pointingHandCursor]];
	}
}

- (void)updateHoverAtPoint:(NSPoint)pt {
	BOOL nextNetHint = !NSIsEmptyRect(_netHintRect) && NSPointInRect(pt, _netHintRect);
	NSInteger nextService = -1;
	if (!nextNetHint) {
		for (NSUInteger i = 0; i < _serviceRects.count; i++) {
			if (NSPointInRect(pt, _serviceRects[i].rectValue)) {
				nextService = (NSInteger)i;
				break;
			}
		}
	}
	BOOL nextToggle = !nextNetHint && nextService == -1 && !NSIsEmptyRect(_toggleRect) && NSPointInRect(pt, _toggleRect);
	NSInteger nextPod = -1;
	if (!nextNetHint && nextService == -1 && !nextToggle) {
		for (NSUInteger i = 0; i < _podRects.count; i++) {
			if (NSPointInRect(pt, _podRects[i].rectValue)) {
				nextPod = (NSInteger)i;
				break;
			}
		}
	}
	if (nextNetHint != _hoveredNetHint || nextService != _hoveredService || nextToggle != _hoveredToggle || nextPod != _hoveredPod) {
		_hoveredNetHint = nextNetHint;
		_hoveredService = nextService;
		_hoveredToggle = nextToggle;
		_hoveredPod = nextPod;
		[self setNeedsDisplay:YES];
	}
}

- (void)mouseMoved:(NSEvent *)event {
	[self updateHoverAtPoint:[self convertPoint:event.locationInWindow fromView:nil]];
}

- (void)mouseExited:(NSEvent *)event {
	(void)event;
	if (_hoveredNetHint || _hoveredService != -1 || _hoveredToggle || _hoveredPod != -1) {
		_hoveredNetHint = NO;
		_hoveredService = -1;
		_hoveredToggle = NO;
		_hoveredPod = -1;
		[self setNeedsDisplay:YES];
	}
}

- (void)mouseDown:(NSEvent *)event {
	NSPoint pt = [self convertPoint:event.locationInWindow fromView:nil];
	if (!NSIsEmptyRect(_netHintRect) && NSPointInRect(pt, _netHintRect)) {
		NSPasteboard *pb = [NSPasteboard generalPasteboard];
		[pb clearContents];
		[pb setString:@"ashore k8s net enable" forType:NSPasteboardTypeString];
		return;
	}
	for (NSUInteger i = 0; i < _serviceRects.count; i++) {
		if (!NSPointInRect(pt, _serviceRects[i].rectValue)) {
			continue;
		}
		NSDictionary *svc = _visibleServices[i];
		if (_netEnabled) {
			NSString *urlStr = [svc[@"url"] isKindOfClass:[NSString class]] ? svc[@"url"] : @"";
			NSURL *u = urlStr.length > 0 ? [NSURL URLWithString:urlStr] : nil;
			if (u != nil) {
				[[NSWorkspace sharedWorkspace] openURL:u];
				ashoreClosePanel();
			}
		} else {
			NSPasteboard *pb = [NSPasteboard generalPasteboard];
			[pb clearContents];
			[pb setString:@"ashore k8s net enable" forType:NSPasteboardTypeString];
		}
		return;
	}
	if (!NSIsEmptyRect(_toggleRect) && NSPointInRect(pt, _toggleRect)) {
		if (self.onToggleSystem != nil) {
			self.onToggleSystem();
		}
		return;
	}
	[super mouseDown:event];
}

- (NSMenu *)menuForEvent:(NSEvent *)event {
	NSPoint pt = [self convertPoint:event.locationInWindow fromView:nil];
	for (NSUInteger i = 0; i < _serviceRects.count; i++) {
		if (!NSPointInRect(pt, _serviceRects[i].rectValue)) {
			continue;
		}
		NSDictionary *svc = _visibleServices[i];
		NSString *addr = [svc[@"address"] isKindOfClass:[NSString class]] ? svc[@"address"] : @"";
		NSString *urlStr = [svc[@"url"] isKindOfClass:[NSString class]] ? svc[@"url"] : @"";
		if (addr.length == 0) {
			return nil;
		}
		AshoreServiceMenuTarget *target = [[AshoreServiceMenuTarget alloc] init];
		target.address = addr;
		target.urlString = urlStr;
		_menuTarget = target;

		NSMenu *menu = [[NSMenu alloc] init];
		menu.delegate = self;

		if (_netEnabled && urlStr.length > 0) {
			NSMenuItem *open = [[NSMenuItem alloc] initWithTitle:@"Open in Browser" action:@selector(openInBrowser:) keyEquivalent:@""];
			open.target = target;
			[menu addItem:open];
			[menu addItem:[NSMenuItem separatorItem]];
		}

		NSMenuItem *copyAddr = [[NSMenuItem alloc] initWithTitle:@"Copy Address" action:@selector(copyAddress:) keyEquivalent:@""];
		copyAddr.target = target;
		[menu addItem:copyAddr];

		if (urlStr.length > 0) {
			NSMenuItem *copyURL = [[NSMenuItem alloc] initWithTitle:@"Copy URL" action:@selector(copyURL:) keyEquivalent:@""];
			copyURL.target = target;
			[menu addItem:copyURL];
		}

		if (!_netEnabled) {
			[menu addItem:[NSMenuItem separatorItem]];
			NSMenuItem *enableCmd = [[NSMenuItem alloc] initWithTitle:@"Copy \"ashore k8s net enable\"" action:@selector(copyEnableCmd:) keyEquivalent:@""];
			enableCmd.target = target;
			[menu addItem:enableCmd];
		}

		return menu;
	}
	for (NSUInteger i = 0; i < _podRects.count; i++) {
		if (!NSPointInRect(pt, _podRects[i].rectValue)) {
			continue;
		}
		NSDictionary *pod = _visiblePods[i];
		NSString *ns = [pod[@"namespace"] isKindOfClass:[NSString class]] ? pod[@"namespace"] : @"";
		NSString *name = [pod[@"name"] isKindOfClass:[NSString class]] ? pod[@"name"] : @"";
		if (ns.length == 0 || name.length == 0) {
			return nil;
		}
		AshorePodMenuTarget *target = [[AshorePodMenuTarget alloc] init];
		target.namespaceName = ns;
		target.podName = name;
		_menuTarget = target;

		NSMenu *menu = [[NSMenu alloc] init];
		menu.delegate = self;

		NSMenuItem *logs = [[NSMenuItem alloc] initWithTitle:@"Logs" action:@selector(openLogs:) keyEquivalent:@""];
		logs.target = target;
		[menu addItem:logs];

		NSMenuItem *shell = [[NSMenuItem alloc] initWithTitle:@"Shell" action:@selector(openShell:) keyEquivalent:@""];
		shell.target = target;
		[menu addItem:shell];

		[menu addItem:[NSMenuItem separatorItem]];

		NSMenuItem *del = [[NSMenuItem alloc] initWithTitle:@"Delete Pod" action:@selector(deletePod:) keyEquivalent:@""];
		del.target = target;
		[menu addItem:del];

		[menu addItem:[NSMenuItem separatorItem]];

		NSMenuItem *copy = [[NSMenuItem alloc] initWithTitle:@"Copy Pod Name" action:@selector(copyName:) keyEquivalent:@""];
		copy.target = target;
		[menu addItem:copy];

		return menu;
	}
	return nil;
}

- (void)menuWillOpen:(NSMenu *)menu {
	(void)menu;
	if (!_contextMenuOpen) {
		_contextMenuOpen = YES;
		ashoreBeginPopupMenu();
	}
}

- (void)menuDidClose:(NSMenu *)menu {
	(void)menu;
	if (_contextMenuOpen) {
		_contextMenuOpen = NO;
		ashoreEndPopupMenu();
	}
}

- (void)drawRect:(NSRect)dirty {
	(void)dirty;
	BOOL dark = [self dark];

	CGFloat y = 0;
	if (_visibleServices.count > 0) {
		[self drawServicesHeaderAtY:y dark:dark];
		y += kServiceHeaderRow;
		for (NSUInteger i = 0; i < _visibleServices.count; i++) {
			[self drawService:_visibleServices[i] atY:y hovered:(_hoveredService == (NSInteger)i) dark:dark];
			y += kServiceRow;
		}
		y += kServiceSectionGap;

		// Subtle divider + PODS section header
		[[NSColor colorWithWhite:dark ? 1.0 : 0.0 alpha:dark ? 0.10 : 0.08] setFill];
		NSRectFill(NSMakeRect(kPad, y - 3, kWidth - 2 * kPad, 0.5));
		drawText(@"PODS", NSMakeRect(kPad, y + 3, 120, 14),
			 [NSFont systemFontOfSize:10 weight:NSFontWeightSemibold],
			 NSColor.tertiaryLabelColor, NSTextAlignmentLeft);
		y += kServiceHeaderRow;
	}

	if (_userPods.count == 0 && _systemPods.count == 0) {
		drawText(@"No pods", NSMakeRect(kPad, y + 2, kWidth - 2 * kPad, 18),
			 [NSFont systemFontOfSize:12], NSColor.tertiaryLabelColor, NSTextAlignmentLeft);
		return;
	}

	for (NSUInteger i = 0; i < _userPods.count; i++) {
		[self drawPod:_userPods[i] atY:y hovered:(_hoveredPod == (NSInteger)i) dark:dark];
		y += kPodRow;
	}

	if (_userPods.count == 0 && _systemPods.count > 0) {
		drawText(@"No workload pods", NSMakeRect(kPad, y + 2, kWidth - 2 * kPad, 16),
			 [NSFont systemFontOfSize:11.5], NSColor.tertiaryLabelColor, NSTextAlignmentLeft);
		y += kEmptyWorkloadsRow;
	}

	if (_systemPods.count > 0) {
		[self drawSystemToggleAtY:y dark:dark];
		y += kSystemToggleRow;
		if (_showSystem) {
			for (NSUInteger i = 0; i < _systemPods.count; i++) {
				NSInteger visIdx = (NSInteger)(_userPods.count + i);
				[self drawPod:_systemPods[i] atY:y hovered:(_hoveredPod == visIdx) dark:dark];
				y += kPodRow;
			}
		}
	}
}

- (void)drawServicesHeaderAtY:(CGFloat)y dark:(BOOL)dark {
	(void)dark;
	drawText(@"SERVICES", NSMakeRect(kPad, y + 3, 120, 14),
		 [NSFont systemFontOfSize:10 weight:NSFontWeightSemibold],
		 NSColor.tertiaryLabelColor, NSTextAlignmentLeft);
	if (_netEnabled) {
		drawText(@"*.ashore.local", NSMakeRect(kWidth - kPad - 130, y + 3, 130, 14),
			 [NSFont systemFontOfSize:10 weight:NSFontWeightMedium],
			 NSColor.secondaryLabelColor, NSTextAlignmentRight);
	} else {
		NSColor *hintColor = _hoveredNetHint ? NSColor.labelColor : NSColor.systemOrangeColor;
		drawText(@"net off · copy setup", NSMakeRect(kWidth - kPad - 130, y + 3, 130, 14),
			 [NSFont systemFontOfSize:10 weight:NSFontWeightMedium],
			 hintColor, NSTextAlignmentRight);
	}
}

- (void)drawService:(NSDictionary *)svc atY:(CGFloat)y hovered:(BOOL)hovered dark:(BOOL)dark {
	if (hovered) {
		NSRect hi = NSMakeRect(kPad - 6, y + 1, kWidth - 2 * (kPad - 6), kServiceRow - 2);
		[[NSColor colorWithWhite:dark ? 1.0 : 0.0 alpha:dark ? 0.08 : 0.06] setFill];
		[[NSBezierPath bezierPathWithRoundedRect:hi xRadius:6 yRadius:6] fill];
	}

	NSString *addr = [svc[@"address"] isKindOfClass:[NSString class]] ? svc[@"address"] : @"";
	NSRange colon = [addr rangeOfString:@":"];
	NSString *displayHost = colon.location != NSNotFound ? [addr substringToIndex:colon.location] : addr;
	NSString *type = [svc[@"type"] isKindOfClass:[NSString class]] ? svc[@"type"] : @"";
	NSArray *ports = [svc[@"ports"] isKindOfClass:[NSArray class]] ? svc[@"ports"] : @[];
	BOOL isLB = [type isEqualToString:@"LoadBalancer"];

	NSColor *dotColor = !_netEnabled ? NSColor.tertiaryLabelColor : (isLB ? NSColor.systemGreenColor : rxColor());
	[dotColor setFill];
	[[NSBezierPath bezierPathWithOvalInRect:NSMakeRect(kPad, y + 9, kPodDotSize, kPodDotSize)] fill];

	CGFloat rightX = kWidth - kPad;
	NSString *badge = portBadge(ports);
	if (badge != nil) {
		NSFont *portFont = [NSFont monospacedDigitSystemFontOfSize:10.5 weight:NSFontWeightRegular];
		CGFloat w = ceil([badge sizeWithAttributes:@{NSFontAttributeName: portFont}].width) + 2;
		rightX -= w;
		drawText(badge, NSMakeRect(rightX, y + 5, w, 14), portFont, NSColor.secondaryLabelColor, NSTextAlignmentRight);
		rightX -= 6;
	}
	if (isLB) {
		NSFont *lbFont = [NSFont systemFontOfSize:9 weight:NSFontWeightSemibold];
		CGFloat pillW = 22;
		rightX -= pillW;
		NSRect pill = NSMakeRect(rightX, y + 5, pillW, 13.5);
		[[NSColor.systemGreenColor colorWithAlphaComponent:dark ? 0.22 : 0.14] setFill];
		[[NSBezierPath bezierPathWithRoundedRect:pill xRadius:3.5 yRadius:3.5] fill];
		drawText(@"LB", NSMakeRect(NSMinX(pill), y + 5.5, pillW, 12), lbFont, NSColor.systemGreenColor, NSTextAlignmentCenter);
		rightX -= 6;
	}

	CGFloat textX = kPad + kPodDotSize + 7;
	CGFloat textW = MAX(40, rightX - textX);
	NSColor *addrColor = _netEnabled ? NSColor.labelColor : NSColor.secondaryLabelColor;
	drawText(displayHost, NSMakeRect(textX, y + 4.5, textW, 15),
		 [NSFont monospacedDigitSystemFontOfSize:11.5 weight:NSFontWeightMedium],
		 addrColor, NSTextAlignmentLeft);
}

- (void)drawSystemToggleAtY:(CGFloat)y dark:(BOOL)dark {
	NSRect rowRect = NSMakeRect(kPad - 6, y + 2, kWidth - 2 * (kPad - 6), kSystemToggleRow - 4);
	if (_hoveredToggle) {
		[[NSColor colorWithWhite:dark ? 1.0 : 0.0 alpha:dark ? 0.08 : 0.06] setFill];
		[[NSBezierPath bezierPathWithRoundedRect:rowRect xRadius:6 yRadius:6] fill];
	}
	NSString *arrowStr = _showSystem ? @"▾" : @"▸";
	NSString *unit = _systemPods.count == 1 ? @"pod" : @"pods";
	NSString *title = [NSString stringWithFormat:@"%@ kube-system (%lu %@)",
			   arrowStr, (unsigned long)_systemPods.count, unit];
	drawText(title, NSMakeRect(kPad, y + 6, kWidth - 2 * kPad, 16),
		 [NSFont systemFontOfSize:11 weight:NSFontWeightMedium],
		 NSColor.secondaryLabelColor, NSTextAlignmentLeft);
}

- (void)drawPod:(NSDictionary *)pod atY:(CGFloat)y hovered:(BOOL)hovered dark:(BOOL)dark {
	if (hovered) {
		NSRect hi = NSMakeRect(kPad - 6, y, kWidth - 2 * (kPad - 6), kPodRow - 4);
		[[NSColor colorWithWhite:dark ? 1.0 : 0.0 alpha:dark ? 0.07 : 0.05] setFill];
		[[NSBezierPath bezierPathWithRoundedRect:hi xRadius:8 yRadius:8] fill];
	}

	NSString *name = [pod[@"name"] isKindOfClass:[NSString class]] ? pod[@"name"] : @"";
	NSString *ns = [pod[@"namespace"] isKindOfClass:[NSString class]] ? pod[@"namespace"] : @"";
	NSString *status = [pod[@"status"] isKindOfClass:[NSString class]] ? pod[@"status"] : @"";
	NSString *health = [pod[@"health"] isKindOfClass:[NSString class]] ? pod[@"health"] : @"";
	NSString *ready = [pod[@"ready"] isKindOfClass:[NSString class]] ? pod[@"ready"] : @"";
	NSInteger restarts = [pod[@"restarts"] isKindOfClass:[NSNumber class]] ? [pod[@"restarts"] integerValue] : 0;
	NSString *cpu = [pod[@"cpu"] isKindOfClass:[NSString class]] ? pod[@"cpu"] : @"—";
	NSString *mem = [pod[@"mem"] isKindOfClass:[NSString class]] ? pod[@"mem"] : @"—";

	// Line 1: health dot + pod name + right-aligned [namespace] [restarts] [ready]
	CGFloat line1Y = y + 3;
	[podHealthColor(health) setFill];
	[[NSBezierPath bezierPathWithOvalInRect:NSMakeRect(kPad, line1Y + 4.5, kPodDotSize, kPodDotSize)] fill];

	CGFloat rightX = kWidth - kPad;
	NSFont *metaFont = [NSFont monospacedDigitSystemFontOfSize:10.5 weight:NSFontWeightMedium];
	if (ready.length > 0) {
		CGFloat w = ceil([ready sizeWithAttributes:@{NSFontAttributeName: metaFont}].width) + 2;
		rightX -= w;
		drawText(ready, NSMakeRect(rightX, line1Y + 1, w, 14), metaFont, NSColor.secondaryLabelColor, NSTextAlignmentRight);
		rightX -= 6;
	}
	if (restarts > 0) {
		NSString *rText = [NSString stringWithFormat:@"↻%ld", (long)restarts];
		CGFloat w = ceil([rText sizeWithAttributes:@{NSFontAttributeName: metaFont}].width) + 2;
		rightX -= w;
		drawText(rText, NSMakeRect(rightX, line1Y + 1, w, 14), metaFont, NSColor.systemOrangeColor, NSTextAlignmentRight);
		rightX -= 6;
	}
	if (ns.length > 0 && ![ns isEqualToString:@"default"]) {
		NSFont *nsFont = [NSFont systemFontOfSize:9.5 weight:NSFontWeightMedium];
		CGFloat textW = ceil([ns sizeWithAttributes:@{NSFontAttributeName: nsFont}].width);
		CGFloat pillW = MIN(textW + 2 * kPodBadgePadX, 86);
		rightX -= pillW;
		NSRect pill = NSMakeRect(rightX, line1Y + 0.5, pillW, 14.5);
		[[NSColor colorWithWhite:dark ? 1.0 : 0.0 alpha:dark ? 0.10 : 0.07] setFill];
		[[NSBezierPath bezierPathWithRoundedRect:pill xRadius:kPodBadgeRadius yRadius:kPodBadgeRadius] fill];
		drawText(ns, NSMakeRect(NSMinX(pill) + kPodBadgePadX, line1Y + 1.5, pillW - 2 * kPodBadgePadX, 13),
			 nsFont, NSColor.secondaryLabelColor, NSTextAlignmentCenter);
		rightX -= 6;
	}

	CGFloat nameX = kPad + kPodDotSize + 7;
	CGFloat nameW = MAX(40, rightX - nameX);
	drawText(name, NSMakeRect(nameX, line1Y, nameW, 15),
		 [NSFont systemFontOfSize:12 weight:NSFontWeightMedium], NSColor.labelColor, NSTextAlignmentLeft);

	// Line 2: CPU | Memory | Status
	CGFloat line2Y = y + 21;
	NSFont *valFont = [NSFont monospacedDigitSystemFontOfSize:11 weight:NSFontWeightRegular];
	drawText(cpu, NSMakeRect(colX(0), line2Y, kCol, 14), valFont, NSColor.labelColor, NSTextAlignmentRight);
	drawText(mem, NSMakeRect(colX(1), line2Y, kCol, 14), valFont, NSColor.labelColor, NSTextAlignmentRight);
	drawText(status, NSMakeRect(colX(2), line2Y, kCol, 14),
		 [NSFont systemFontOfSize:10.5 weight:NSFontWeightMedium],
		 podStatusTextColor(health), NSTextAlignmentRight);

	// Line 3: mini CPU & Memory sparklines
	CGFloat chartY = y + 37;
	CGFloat chartH = 13;
	CGFloat fill = dark ? 0.24 : 0.16;
	CGFloat wash = dark ? 0.15 : 0.10;

	NSArray *cpuH = pod[@"cpuH"];
	NSRect cpuTrack = NSMakeRect(colX(0), chartY, kCol, chartH);
	drawTrack(cpuTrack, cpuColor(), wash);
	drawSeries(cpuH, NSInsetRect(cpuTrack, 1, 2), cpuColor(), chartMax(arrayMax(cpuH)), NO, fill, 1.2);

	NSArray *memH = pod[@"memH"];
	NSRect memTrack = NSMakeRect(colX(1), chartY, kCol, chartH);
	drawTrack(memTrack, memColor(), wash);
	drawSeries(memH, NSInsetRect(memTrack, 1, 2), memColor(), chartMax(arrayMax(memH)), NO, fill, 1.2);
}

@end
