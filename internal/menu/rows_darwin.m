#import "panel_internal.h"

static const CGFloat kBadgePadX = 4.0;
static const CGFloat kBadgeGap = 3.0;
static const CGFloat kBadgeRadius = 4.0;
static const CGFloat kBadgeNameGap = 8.0;

@interface AshorePortHit : NSObject
@property(nonatomic, assign) NSRect rect;
@property(nonatomic, assign) uint16_t port;
@property(nonatomic, assign) BOOL overflow;
@property(nonatomic, copy) NSString *label;
@property(nonatomic, copy) NSArray<NSNumber *> *allPorts;
@property(nonatomic, assign) NSUInteger rowIndex;
@end

@implementation AshorePortHit
@end

static NSFont *badgeFont(void) {
	return [NSFont monospacedDigitSystemFontOfSize:11 weight:NSFontWeightMedium];
}

static NSArray<NSNumber *> *validPorts(id raw) {
	if (![raw isKindOfClass:[NSArray class]]) {
		return @[];
	}
	NSMutableArray<NSNumber *> *out = [NSMutableArray array];
	for (id v in (NSArray *)raw) {
		if (![v isKindOfClass:[NSNumber class]]) {
			continue;
		}
		NSInteger p = [v integerValue];
		if (p <= 0 || p > 65535) {
			continue;
		}
		[out addObject:@((uint16_t)p)];
	}
	return out;
}

static NSString *portURLString(uint16_t port) {
	return [NSString stringWithFormat:@"http://127.0.0.1:%u", (unsigned int)port];
}

static void openPortURL(uint16_t port) {
	NSURL *url = [NSURL URLWithString:portURLString(port)];
	if (url != nil) {
		[[NSWorkspace sharedWorkspace] openURL:url];
	}
	ashoreClosePanel();
}

static void copyStringToPasteboard(NSString *s) {
	if (s.length == 0) {
		return;
	}
	NSPasteboard *pb = [NSPasteboard generalPasteboard];
	[pb clearContents];
	[pb setString:s forType:NSPasteboardTypeString];
}

static void copyPortURL(uint16_t port) {
	copyStringToPasteboard(portURLString(port));
}

@interface AshoreRowsView (PortActions)
- (void)activatePortHit:(AshorePortHit *)hit copyOnly:(BOOL)copyOnly event:(NSEvent *)event;
@end

@interface AshorePortAccessibilityElement : NSAccessibilityElement
@property(nonatomic, weak) AshoreRowsView *rowsView;
@property(nonatomic, strong) AshorePortHit *hit;
@end

@implementation AshorePortAccessibilityElement

- (BOOL)accessibilityPerformPress {
	AshoreRowsView *view = self.rowsView;
	AshorePortHit *hit = self.hit;
	if (view == nil || hit == nil) {
		return NO;
	}
	[view activatePortHit:hit copyOnly:NO event:nil];
	return YES;
}

- (NSArray<NSAccessibilityCustomAction *> *)accessibilityCustomActions {
	AshorePortHit *hit = self.hit;
	if (hit == nil || hit.overflow) {
		return @[];
	}
	__weak typeof(self) weakSelf = self;
	NSAccessibilityCustomAction *copyAction =
		[[NSAccessibilityCustomAction alloc] initWithName:@"Copy URL"
							  handler:^BOOL {
		AshorePortAccessibilityElement *strongSelf = weakSelf;
		if (strongSelf == nil || strongSelf.rowsView == nil || strongSelf.hit == nil) {
			return NO;
		}
		[strongSelf.rowsView activatePortHit:strongSelf.hit copyOnly:YES event:nil];
		return YES;
	}];
	return @[ copyAction ];
}

@end

@interface AshoreRowsView () <NSMenuDelegate> {
	NSArray *_rows;
	NSMutableArray<AshorePortHit *> *_portHits;
	NSMutableArray<NSNumber *> *_rowNameWidths;
	NSTrackingArea *_trackingArea;
	NSUInteger _hoveredIndex;
	NSUInteger _pressedIndex;
	NSUInteger _copiedIndex;
	uint64_t _copiedGen;
	BOOL _pointingCursor;
	BOOL _overflowMenuOpen;
	BOOL _contextMenuOpen;
}
@end

@implementation AshoreRowsView

- (instancetype)initWithFrame:(NSRect)frame {
	self = [super initWithFrame:frame];
	if (self == nil) {
		return nil;
	}
	_portHits = [NSMutableArray array];
	_rowNameWidths = [NSMutableArray array];
	_hoveredIndex = NSNotFound;
	_pressedIndex = NSNotFound;
	_copiedIndex = NSNotFound;
	return self;
}

- (BOOL)isFlipped { return YES; }

- (BOOL)dark { return isDark(self.effectiveAppearance); }

- (BOOL)acceptsFirstMouse:(NSEvent *)event {
	(void)event;
	return YES;
}

- (NSArray *)rows {
	return _rows;
}

- (void)setRows:(NSArray *)rows {
	AshorePortHit *prevPressed = _pressedIndex < _portHits.count ? _portHits[_pressedIndex] : nil;
	AshorePortHit *prevCopied = _copiedIndex < _portHits.count ? _portHits[_copiedIndex] : nil;
	_rows = rows;
	[self rebuildPortHits];
	_pressedIndex = [self indexMatchingHit:prevPressed];
	_copiedIndex = [self indexMatchingHit:prevCopied];
	[self syncHoverToCurrentMouse];
}

- (void)viewDidChangeEffectiveAppearance {
	[self setNeedsDisplay:YES];
}

- (void)viewWillMoveToWindow:(NSWindow *)newWindow {
	[super viewWillMoveToWindow:newWindow];
	if (newWindow == nil) {
		[self setHoveredIndex:NSNotFound redraw:NO];
		_pressedIndex = NSNotFound;
	}
}

- (void)updateTrackingAreas {
	[super updateTrackingAreas];
	if (_trackingArea != nil) {
		[self removeTrackingArea:_trackingArea];
		_trackingArea = nil;
	}
	NSTrackingAreaOptions opts = NSTrackingMouseMoved |
				     NSTrackingMouseEnteredAndExited |
				     NSTrackingActiveAlways |
				     NSTrackingInVisibleRect;
	_trackingArea = [[NSTrackingArea alloc] initWithRect:NSZeroRect
						     options:opts
						       owner:self
						    userInfo:nil];
	[self addTrackingArea:_trackingArea];
}

- (NSUInteger)indexMatchingHit:(AshorePortHit *)target {
	if (target == nil) {
		return NSNotFound;
	}
	for (NSUInteger i = 0; i < _portHits.count; i++) {
		AshorePortHit *h = _portHits[i];
		if (h.rowIndex == target.rowIndex && h.overflow == target.overflow && h.port == target.port) {
			return i;
		}
	}
	return NSNotFound;
}

- (void)rebuildPortHits {
	[_portHits removeAllObjects];
	[_rowNameWidths removeAllObjects];
	NSArray *rows = _rows;
	if (![rows isKindOfClass:[NSArray class]]) {
		return;
	}
	NSFont *font = badgeFont();
	NSDictionary *attrs = @{NSFontAttributeName: font};
	for (NSUInteger i = 0; i < rows.count; i++) {
		NSDictionary *row = rows[i];
		CGFloat defaultNameW = kWidth - 2 * kPad;
		if (![row isKindOfClass:[NSDictionary class]]) {
			[_rowNameWidths addObject:@(defaultNameW)];
			continue;
		}
		NSArray<NSNumber *> *ports = validPorts(row[@"ports"]);
		if (ports.count == 0) {
			[_rowNameWidths addObject:@(defaultNameW)];
			continue;
		}
		NSUInteger show = ports.count <= 3 ? ports.count : 2;
		NSMutableArray<AshorePortHit *> *rowHits = [NSMutableArray arrayWithCapacity:show + 1];
		for (NSUInteger j = 0; j < show; j++) {
			uint16_t p = [ports[j] unsignedShortValue];
			AshorePortHit *hit = [[AshorePortHit alloc] init];
			hit.port = p;
			hit.overflow = NO;
			hit.label = [NSString stringWithFormat:@":%u", (unsigned int)p];
			hit.allPorts = ports;
			hit.rowIndex = i;
			[rowHits addObject:hit];
		}
		if (ports.count > show) {
			AshorePortHit *hit = [[AshorePortHit alloc] init];
			hit.port = 0;
			hit.overflow = YES;
			hit.label = [NSString stringWithFormat:@"+%lu", (unsigned long)(ports.count - show)];
			hit.allPorts = ports;
			hit.rowIndex = i;
			[rowHits addObject:hit];
		}

		CGFloat totalW = 0;
		NSMutableArray<NSNumber *> *widths = [NSMutableArray arrayWithCapacity:rowHits.count];
		for (NSUInteger j = 0; j < rowHits.count; j++) {
			CGSize sz = [rowHits[j].label sizeWithAttributes:attrs];
			CGFloat w = ceil(sz.width) + 2 * kBadgePadX;
			[widths addObject:@(w)];
			totalW += w;
		}
		if (rowHits.count > 1) {
			totalW += kBadgeGap * (CGFloat)(rowHits.count - 1);
		}

		CGFloat top = (CGFloat)i * kRow;
		CGFloat startX = kWidth - kPad - totalW;
		CGFloat x = startX;
		for (NSUInteger j = 0; j < rowHits.count; j++) {
			CGFloat w = [widths[j] doubleValue];
			rowHits[j].rect = NSMakeRect(x, top, w, kRowName);
			[_portHits addObject:rowHits[j]];
			x += w + kBadgeGap;
		}

		CGFloat nameW = startX - kPad - kBadgeNameGap;
		if (nameW < 0) {
			nameW = 0;
		}
		[_rowNameWidths addObject:@(nameW)];
	}
}

- (NSUInteger)portHitIndexAtPoint:(NSPoint)pt {
	if (!NSPointInRect(pt, self.visibleRect)) {
		return NSNotFound;
	}
	for (NSUInteger i = 0; i < _portHits.count; i++) {
		if (NSPointInRect(pt, _portHits[i].rect)) {
			return i;
		}
	}
	return NSNotFound;
}

- (void)applyCursorForHover:(BOOL)hovering {
	if (hovering) {
		[[NSCursor pointingHandCursor] set];
		_pointingCursor = YES;
	} else if (_pointingCursor) {
		[[NSCursor arrowCursor] set];
		_pointingCursor = NO;
	}
}

- (void)setHoveredIndex:(NSUInteger)idx redraw:(BOOL)redraw {
	BOOL changed = (idx != _hoveredIndex);
	_hoveredIndex = idx;
	[self applyCursorForHover:(idx != NSNotFound)];
	if (changed && redraw) {
		[self setNeedsDisplay:YES];
	}
}

- (BOOL)isMenuOpen {
	return _overflowMenuOpen || _contextMenuOpen;
}

- (void)menuWillOpen:(NSMenu *)menu {
	(void)menu;
	_contextMenuOpen = YES;
	ashoreBeginPopupMenu();
	[self applyCursorForHover:NO];
}

- (void)menuDidClose:(NSMenu *)menu {
	(void)menu;
	_contextMenuOpen = NO;
	ashoreEndPopupMenu();
	[self syncHoverToCurrentMouse];
	[self setNeedsDisplay:YES];
}

- (void)syncHoverToCurrentMouse {
	if ([self isMenuOpen]) {
		return;
	}
	if (self.window == nil || !self.window.visible) {
		[self setHoveredIndex:NSNotFound redraw:NO];
		return;
	}
	NSPoint winPt = [self.window mouseLocationOutsideOfEventStream];
	NSPoint pt = [self convertPoint:winPt fromView:nil];
	NSUInteger idx = [self portHitIndexAtPoint:pt];
	[self setHoveredIndex:idx redraw:NO];
}

- (void)mouseEntered:(NSEvent *)event {
	if ([self isMenuOpen]) {
		return;
	}
	NSPoint pt = [self convertPoint:event.locationInWindow fromView:nil];
	[self setHoveredIndex:[self portHitIndexAtPoint:pt] redraw:YES];
}

- (void)mouseMoved:(NSEvent *)event {
	if ([self isMenuOpen]) {
		return;
	}
	NSPoint pt = [self convertPoint:event.locationInWindow fromView:nil];
	[self setHoveredIndex:[self portHitIndexAtPoint:pt] redraw:YES];
}

- (void)mouseExited:(NSEvent *)event {
	(void)event;
	if ([self isMenuOpen]) {
		return;
	}
	[self setHoveredIndex:NSNotFound redraw:YES];
}

- (void)mouseDown:(NSEvent *)event {
	NSPoint pt = [self convertPoint:event.locationInWindow fromView:nil];
	NSUInteger idx = [self portHitIndexAtPoint:pt];
	if (idx == NSNotFound) {
		if (_pressedIndex != NSNotFound) {
			_pressedIndex = NSNotFound;
			[self setNeedsDisplay:YES];
		}
		[super mouseDown:event];
		return;
	}
	AshorePortHit *hit = _portHits[idx];
	if (hit.overflow) {
		_pressedIndex = idx;
		_overflowMenuOpen = YES;
		[self applyCursorForHover:NO];
		[self setNeedsDisplay:YES];
		[self displayIfNeeded];
		[self showOverflowMenuForHit:hit event:event];
		_overflowMenuOpen = NO;
		_pressedIndex = NSNotFound;
		[self syncHoverToCurrentMouse];
		[self setNeedsDisplay:YES];
		return;
	}
	_hoveredIndex = idx;
	_pressedIndex = idx;
	[self setNeedsDisplay:YES];
}

- (void)mouseDragged:(NSEvent *)event {
	if (_pressedIndex == NSNotFound) {
		[super mouseDragged:event];
		return;
	}
	NSPoint pt = [self convertPoint:event.locationInWindow fromView:nil];
	NSUInteger idx = [self portHitIndexAtPoint:pt];
	[self setHoveredIndex:(idx == _pressedIndex ? idx : NSNotFound) redraw:YES];
}

- (void)mouseUp:(NSEvent *)event {
	if (_pressedIndex == NSNotFound) {
		[super mouseUp:event];
		return;
	}
	NSUInteger pressed = _pressedIndex;
	_pressedIndex = NSNotFound;
	NSPoint pt = [self convertPoint:event.locationInWindow fromView:nil];
	NSUInteger idx = [self portHitIndexAtPoint:pt];
	[self setNeedsDisplay:YES];
	if (idx != pressed || pressed >= _portHits.count) {
		[self setHoveredIndex:idx redraw:YES];
		return;
	}
	AshorePortHit *hit = _portHits[pressed];
	BOOL optionHeld = (event.modifierFlags & NSEventModifierFlagOption) != 0;
	[self activatePortHit:hit copyOnly:optionHeld event:event];
}

- (void)flashCopiedAtIndex:(NSUInteger)idx {
	if (idx >= _portHits.count) {
		return;
	}
	_copiedIndex = idx;
	uint64_t gen = ++_copiedGen;
	[self setNeedsDisplay:YES];
	__weak typeof(self) weakSelf = self;
	dispatch_after(dispatch_time(DISPATCH_TIME_NOW, (int64_t)(600 * NSEC_PER_MSEC)), dispatch_get_main_queue(), ^{
		AshoreRowsView *strongSelf = weakSelf;
		if (strongSelf == nil || strongSelf->_copiedGen != gen) {
			return;
		}
		strongSelf->_copiedIndex = NSNotFound;
		[strongSelf setNeedsDisplay:YES];
	});
}

- (void)activatePortHit:(AshorePortHit *)hit copyOnly:(BOOL)copyOnly event:(NSEvent *)event {
	if (hit == nil) {
		return;
	}
	if (hit.overflow) {
		BOOL wasOpen = _overflowMenuOpen;
		_overflowMenuOpen = YES;
		[self applyCursorForHover:NO];
		[self showOverflowMenuForHit:hit event:event];
		_overflowMenuOpen = wasOpen;
		[self syncHoverToCurrentMouse];
		[self setNeedsDisplay:YES];
		return;
	}
	if (hit.port == 0) {
		return;
	}
	if (copyOnly) {
		copyPortURL(hit.port);
		NSUInteger idx = [self indexMatchingHit:hit];
		if (idx != NSNotFound) {
			[self flashCopiedAtIndex:idx];
		}
		return;
	}
	[self setHoveredIndex:NSNotFound redraw:YES];
	openPortURL(hit.port);
}

- (void)showOverflowMenuForHit:(AshorePortHit *)hit event:(NSEvent *)event {
	if (hit == nil || hit.allPorts.count == 0) {
		return;
	}
	NSMenu *menu = [[NSMenu alloc] init];
	menu.autoenablesItems = NO;
	menu.delegate = self;
	for (NSNumber *portNum in hit.allPorts) {
		uint16_t p = [portNum unsignedShortValue];
		if (p == 0) {
			continue;
		}
		NSString *openTitle = [NSString stringWithFormat:@":%u", (unsigned int)p];
		NSMenuItem *openItem = [[NSMenuItem alloc] initWithTitle:openTitle
								  action:@selector(openPortFromMenu:)
							   keyEquivalent:@""];
		openItem.target = self;
		openItem.representedObject = @(p);
		[menu addItem:openItem];

		NSString *copyTitle = [NSString stringWithFormat:@"Copy %@", portURLString(p)];
		NSMenuItem *copyItem = [[NSMenuItem alloc] initWithTitle:copyTitle
								  action:@selector(copyPortFromMenu:)
							   keyEquivalent:@""];
		copyItem.target = self;
		copyItem.representedObject = @(p);
		copyItem.alternate = YES;
		copyItem.keyEquivalentModifierMask = NSEventModifierFlagOption;
		[menu addItem:copyItem];
	}
	if (menu.numberOfItems == 0) {
		return;
	}
	[menu addItem:[NSMenuItem separatorItem]];
	NSMenuItem *hint = [[NSMenuItem alloc] initWithTitle:@"Option-click to copy URL"
						      action:nil
					       keyEquivalent:@""];
	hint.enabled = NO;
	[menu addItem:hint];

	if (event != nil) {
		[NSMenu popUpContextMenu:menu withEvent:event forView:self];
	} else {
		NSPoint anchor = NSMakePoint(NSMinX(hit.rect), NSMaxY(hit.rect) + 2);
		[menu popUpMenuPositioningItem:nil atLocation:anchor inView:self];
	}
}

- (void)openPortFromMenu:(NSMenuItem *)sender {
	NSNumber *num = [sender.representedObject isKindOfClass:[NSNumber class]] ? sender.representedObject : nil;
	if (num == nil) {
		return;
	}
	uint16_t port = [num unsignedShortValue];
	if (port == 0) {
		return;
	}
	if (([NSEvent modifierFlags] & NSEventModifierFlagOption) != 0) {
		copyPortURL(port);
		return;
	}
	[self setHoveredIndex:NSNotFound redraw:YES];
	openPortURL(port);
}

- (void)copyPortFromMenu:(NSMenuItem *)sender {
	NSNumber *num = [sender.representedObject isKindOfClass:[NSNumber class]] ? sender.representedObject : nil;
	if (num == nil) {
		return;
	}
	uint16_t port = [num unsignedShortValue];
	if (port == 0) {
		return;
	}
	copyPortURL(port);
}

- (NSUInteger)rowIndexAtPoint:(NSPoint)pt {
	if (![_rows isKindOfClass:[NSArray class]] || _rows.count == 0) {
		return NSNotFound;
	}
	if (!NSPointInRect(pt, self.visibleRect) || pt.y < 0) {
		return NSNotFound;
	}
	NSUInteger idx = (NSUInteger)floor(pt.y / kRow);
	if (idx >= _rows.count) {
		return NSNotFound;
	}
	return idx;
}

- (NSMenu *)contextMenuForRowAtIndex:(NSUInteger)idx {
	if (![_rows isKindOfClass:[NSArray class]] || idx >= _rows.count) {
		return nil;
	}
	NSDictionary *row = _rows[idx];
	if (![row isKindOfClass:[NSDictionary class]]) {
		return nil;
	}
	NSString *name = [row[@"name"] isKindOfClass:[NSString class]] ? row[@"name"] : @"";
	NSString *cid = [row[@"id"] isKindOfClass:[NSString class]] ? row[@"id"] : @"";
	NSString *headerTitle = name.length > 0 ? name : (cid.length > 0 ? cid : @"Container");
	BOOL hasID = cid.length > 0;

	NSMenu *menu = [[NSMenu alloc] init];
	menu.autoenablesItems = NO;
	menu.delegate = self;

	NSMenuItem *header = [[NSMenuItem alloc] initWithTitle:headerTitle
							action:nil
						 keyEquivalent:@""];
	header.enabled = NO;
	[menu addItem:header];
	[menu addItem:[NSMenuItem separatorItem]];

	NSMenuItem *copyName = [[NSMenuItem alloc] initWithTitle:@"Copy Name"
							  action:@selector(copyContainerNameFromMenu:)
						   keyEquivalent:@""];
	copyName.target = self;
	copyName.representedObject = [name copy];
	copyName.enabled = name.length > 0;
	[menu addItem:copyName];

	if (hasID) {
		NSMenuItem *copyID = [[NSMenuItem alloc] initWithTitle:@"Copy Container ID"
								action:@selector(copyContainerIDFromMenu:)
							 keyEquivalent:@""];
		copyID.target = self;
		copyID.representedObject = [cid copy];
		[menu addItem:copyID];
	}

	NSMenuItem *logsItem = [[NSMenuItem alloc] initWithTitle:@"Open Logs in Terminal"
							  action:@selector(openContainerLogsFromMenu:)
						   keyEquivalent:@""];
	logsItem.target = self;
	logsItem.representedObject = [cid copy];
	logsItem.enabled = hasID;
	[menu addItem:logsItem];

	NSMenuItem *shellItem = [[NSMenuItem alloc] initWithTitle:@"Open Shell in Terminal"
							   action:@selector(openContainerShellFromMenu:)
						    keyEquivalent:@""];
	shellItem.target = self;
	shellItem.representedObject = [cid copy];
	shellItem.enabled = hasID;
	[menu addItem:shellItem];

	[menu addItem:[NSMenuItem separatorItem]];

	NSMenuItem *restartItem = [[NSMenuItem alloc] initWithTitle:@"Restart Container"
							     action:@selector(restartContainerFromMenu:)
						      keyEquivalent:@""];
	restartItem.target = self;
	restartItem.representedObject = [cid copy];
	restartItem.enabled = hasID;
	[menu addItem:restartItem];

	NSMenuItem *stopItem = [[NSMenuItem alloc] initWithTitle:@"Stop Container"
							  action:@selector(stopContainerFromMenu:)
						   keyEquivalent:@""];
	stopItem.target = self;
	stopItem.representedObject = [cid copy];
	stopItem.enabled = hasID;
	[menu addItem:stopItem];

	return menu;
}

- (NSMenu *)menuForEvent:(NSEvent *)event {
	if (event == nil) {
		return nil;
	}
	NSPoint pt = [self convertPoint:event.locationInWindow fromView:nil];
	NSUInteger idx = [self rowIndexAtPoint:pt];
	if (idx == NSNotFound) {
		return nil;
	}
	return [self contextMenuForRowAtIndex:idx];
}

- (void)rightMouseDown:(NSEvent *)event {
	NSMenu *menu = [self menuForEvent:event];
	if (menu == nil) {
		[super rightMouseDown:event];
		return;
	}
	[self setHoveredIndex:NSNotFound redraw:YES];
	[NSMenu popUpContextMenu:menu withEvent:event forView:self];
}

- (void)copyContainerNameFromMenu:(NSMenuItem *)sender {
	NSString *name = [sender.representedObject isKindOfClass:[NSString class]] ? sender.representedObject : nil;
	copyStringToPasteboard(name);
}

- (void)copyContainerIDFromMenu:(NSMenuItem *)sender {
	NSString *cid = [sender.representedObject isKindOfClass:[NSString class]] ? sender.representedObject : nil;
	copyStringToPasteboard(cid);
}

- (void)openContainerLogsFromMenu:(NSMenuItem *)sender {
	NSString *cid = [sender.representedObject isKindOfClass:[NSString class]] ? sender.representedObject : nil;
	if (cid.length == 0) {
		return;
	}
	ashoreOnContainerLogs([cid UTF8String]);
	ashoreClosePanel();
}

- (void)openContainerShellFromMenu:(NSMenuItem *)sender {
	NSString *cid = [sender.representedObject isKindOfClass:[NSString class]] ? sender.representedObject : nil;
	if (cid.length == 0) {
		return;
	}
	ashoreOnContainerShell([cid UTF8String]);
	ashoreClosePanel();
}

- (void)restartContainerFromMenu:(NSMenuItem *)sender {
	NSString *cid = [sender.representedObject isKindOfClass:[NSString class]] ? sender.representedObject : nil;
	if (cid.length == 0) {
		return;
	}
	ashoreOnContainerRestart([cid UTF8String]);
}

- (void)stopContainerFromMenu:(NSMenuItem *)sender {
	NSString *cid = [sender.representedObject isKindOfClass:[NSString class]] ? sender.representedObject : nil;
	if (cid.length == 0) {
		return;
	}
	ashoreOnContainerStop([cid UTF8String]);
}

- (void)drawPortBadgeAtIndex:(NSUInteger)idx dark:(BOOL)dark font:(NSFont *)font {
	AshorePortHit *hit = _portHits[idx];
	BOOL hovered = (idx == _hoveredIndex);
	BOOL pressed = (idx == _pressedIndex) && (_overflowMenuOpen || hovered);
	BOOL copied = (idx == _copiedIndex);
	if (copied) {
		[[NSColor.systemGreenColor colorWithAlphaComponent:dark ? 0.30 : 0.22] setFill];
		[[NSBezierPath bezierPathWithRoundedRect:hit.rect xRadius:kBadgeRadius yRadius:kBadgeRadius] fill];
	} else if (pressed) {
		[[NSColor.labelColor colorWithAlphaComponent:dark ? 0.26 : 0.18] setFill];
		[[NSBezierPath bezierPathWithRoundedRect:hit.rect xRadius:kBadgeRadius yRadius:kBadgeRadius] fill];
	} else if (hovered) {
		[[NSColor.labelColor colorWithAlphaComponent:dark ? 0.16 : 0.10] setFill];
		[[NSBezierPath bezierPathWithRoundedRect:hit.rect xRadius:kBadgeRadius yRadius:kBadgeRadius] fill];
	}
	NSColor *fg = (hovered || pressed || copied) ? NSColor.labelColor : NSColor.secondaryLabelColor;
	NSRect textRect = NSMakeRect(NSMinX(hit.rect), NSMinY(hit.rect) + 0.5, NSWidth(hit.rect), NSHeight(hit.rect) - 0.5);
	drawText(hit.label, textRect, font, fg, NSTextAlignmentCenter);
}

- (void)drawRect:(NSRect)dirty {
	(void)dirty;
	NSArray *rows = _rows;
	if (![rows isKindOfClass:[NSArray class]] || rows.count == 0) {
		drawText(@"No containers", NSMakeRect(kPad, 0, kWidth - 2 * kPad, 20),
			 [NSFont systemFontOfSize:13], NSColor.secondaryLabelColor, NSTextAlignmentLeft);
		return;
	}
	BOOL dark = [self dark];
	CGFloat fill = dark ? 0.28 : 0.20;
	CGFloat wash = dark ? 0.18 : 0.12;
	NSFont *name = [NSFont systemFontOfSize:12 weight:NSFontWeightMedium];
	NSFont *value = [NSFont monospacedDigitSystemFontOfSize:11 weight:NSFontWeightRegular];
	NSFont *portFont = badgeFont();
	NSUInteger hitCursor = 0;
	for (NSUInteger i = 0; i < rows.count; i++) {
		NSDictionary *row = rows[i];
		if (![row isKindOfClass:[NSDictionary class]]) {
			continue;
		}
		CGFloat top = (CGFloat)i * kRow;
		while (hitCursor < _portHits.count && _portHits[hitCursor].rowIndex < i) {
			hitCursor++;
		}
		while (hitCursor < _portHits.count && _portHits[hitCursor].rowIndex == i) {
			[self drawPortBadgeAtIndex:hitCursor dark:dark font:portFont];
			hitCursor++;
		}
		CGFloat nameW = i < _rowNameWidths.count ? [_rowNameWidths[i] doubleValue] : (kWidth - 2 * kPad);
		drawText(row[@"name"] ?: @"", NSMakeRect(kPad, top, nameW, kRowName), name, NSColor.labelColor, NSTextAlignmentLeft);
		NSArray *vals = @[ row[@"cpu"] ?: @"—", row[@"mem"] ?: @"—", arrow(@"↓ ", row[@"rx"]) ];
		NSArray *hists = @[ row[@"cpuH"] ?: @[], row[@"memH"] ?: @[], row[@"rxH"] ?: @[] ];
		NSArray *colors = @[ cpuColor(), memColor(), rxColor() ];
		CGFloat cy = top + kRowName + kRowValues;
		for (NSUInteger c = 0; c < 3; c++) {
			CGFloat x = colX((int)c);
			NSString *second = @"";
			NSArray *h2 = nil;
			NSColor *c2 = nil;
			BOOL pair = c == 2;
			if (pair) {
				second = arrow(@"↑ ", row[@"tx"]);
				h2 = row[@"txH"];
				c2 = txColor();
			}
			CGFloat ay = pair ? cy - 2 * kValue : cy - kValue;
			drawText(vals[c], NSMakeRect(x, ay, kCol, kValue), value,
				 pair ? colors[c] : NSColor.labelColor, NSTextAlignmentRight);
			if (pair) {
				drawText(second, NSMakeRect(x, cy - kValue, kCol, kValue), value, c2, NSTextAlignmentRight);
			}
			NSRect track = NSMakeRect(x, cy, kCol, kRowChart);
			drawTrack(track, colors[c], wash);
			NSRect chart = NSInsetRect(track, 1, 3);
			NSArray *h1 = hists[c];
			double maxv = arrayMax(h1);
			double max2 = arrayMax(h2);
			if (max2 > maxv) {
				maxv = max2;
			}
			maxv = chartMax(maxv);
			drawSeries(h1, chart, colors[c], maxv, NO, fill, 1.4);
			if (h2 != nil) {
				drawSeries(h2, chart, c2, maxv, NO, 0, 1.25);
			}
		}
	}
}

- (BOOL)isAccessibilityElement { return NO; }

// VoiceOver reads one element per container row (name first), with interactive
// child elements for each visible port badge.
- (NSArray *)accessibilityChildren {
	NSMutableArray *out = [NSMutableArray array];
	NSArray *rows = _rows;
	if (![rows isKindOfClass:[NSArray class]]) {
		return out;
	}
	NSUInteger hitCursor = 0;
	for (NSUInteger i = 0; i < rows.count; i++) {
		NSDictionary *row = rows[i];
		if (![row isKindOfClass:[NSDictionary class]]) {
			continue;
		}
		NSString *name = [row[@"name"] isKindOfClass:[NSString class]] ? row[@"name"] : @"";
		NSString *badge = portBadge(row[@"ports"]);
		NSString *label = badge == nil ? name : [NSString stringWithFormat:@"%@ %@", name, badge];
		NSString *value = [NSString stringWithFormat:@"CPU %@, memory %@, down %@, up %@",
			 row[@"cpu"] ?: @"—", row[@"mem"] ?: @"—", row[@"rx"] ?: @"—", row[@"tx"] ?: @"—"];
		NSRect viewFrame = [self convertRect:NSMakeRect(0, (CGFloat)i * kRow, kWidth, kRow) toView:nil];
		NSRect frame = self.window == nil ? viewFrame : [self.window convertRectToScreen:viewFrame];
		NSAccessibilityElement *el = [NSAccessibilityElement accessibilityElementWithRole:NSAccessibilityRowRole
										    frame:frame
										    label:label
										    parent:self];
		el.accessibilityValue = value;

		while (hitCursor < _portHits.count && _portHits[hitCursor].rowIndex < i) {
			hitCursor++;
		}
		NSMutableArray *portEls = [NSMutableArray array];
		while (hitCursor < _portHits.count && _portHits[hitCursor].rowIndex == i) {
			AshorePortHit *hit = _portHits[hitCursor++];
			NSRect badgeViewFrame = [self convertRect:hit.rect toView:nil];
			NSRect badgeScreenFrame = self.window == nil ? badgeViewFrame : [self.window convertRectToScreen:badgeViewFrame];
			AshorePortAccessibilityElement *pel = [[AshorePortAccessibilityElement alloc] init];
			pel.rowsView = self;
			pel.hit = hit;
			pel.accessibilityParent = el;
			pel.accessibilityFrame = badgeScreenFrame;
			if (hit.overflow) {
				NSUInteger hidden = hit.allPorts.count > 2 ? hit.allPorts.count - 2 : 0;
				pel.accessibilityRole = NSAccessibilityButtonRole;
				pel.accessibilityLabel = [NSString stringWithFormat:@"%@ %lu more ports", name, (unsigned long)hidden];
				pel.accessibilityHelp = @"Show all forwarded ports";
			} else {
				pel.accessibilityRole = NSAccessibilityLinkRole;
				pel.accessibilityLabel = [NSString stringWithFormat:@"%@ %@ (%@)", name, hit.label, portURLString(hit.port)];
				pel.accessibilityHelp = @"Open in browser, or use Copy URL action";
			}
			[portEls addObject:pel];
		}
		if (portEls.count > 0) {
			el.accessibilityChildren = portEls;
		}
		[out addObject:el];
	}
	return out;
}

@end
