#import "panel_internal.h"

static const CGFloat kSegW = 166;
static const CGFloat kSegH = 22;
static const CGFloat kSegDockerW = 90;
static const CGFloat kSegK8sW = kSegW - kSegDockerW;

static NSString *ashoreStateDir(void) {
	NSString *dir = NSProcessInfo.processInfo.environment[@"ASHORE_STATE_DIR"];
	dir = [dir stringByTrimmingCharactersInSet:[NSCharacterSet whitespaceAndNewlineCharacterSet]];
	if (dir.length == 0) {
		dir = [NSHomeDirectory() stringByAppendingPathComponent:@".ashore"];
	}
	return dir;
}

static void openLogFile(NSString *filename) {
	NSString *dir = ashoreStateDir();
	NSString *logPath = [dir stringByAppendingPathComponent:filename];
	NSFileManager *fm = [NSFileManager defaultManager];
	NSString *target = [fm fileExistsAtPath:logPath] ? logPath : dir;
	if ([fm fileExistsAtPath:target]) {
		[[NSWorkspace sharedWorkspace] openURL:[NSURL fileURLWithPath:target]];
	}
}

static NSColor *statusDotColor(NSDictionary *model) {
	NSString *state = [model[@"state"] isKindOfClass:[NSString class]] ? model[@"state"] : @"stopped";
	if ([state isEqualToString:@"running"]) {
		return NSColor.systemGreenColor;
	}
	if ([state isEqualToString:@"starting"]) {
		return NSColor.systemOrangeColor;
	}
	if (modelError(model) != nil) {
		return NSColor.systemRedColor;
	}
	return NSColor.tertiaryLabelColor;
}

static BOOL stateIsLive(NSDictionary *model) {
	NSString *state = [model[@"state"] isKindOfClass:[NSString class]] ? model[@"state"] : @"stopped";
	return [state isEqualToString:@"running"] || [state isEqualToString:@"starting"];
}

@implementation AshoreFlippedView
- (BOOL)isFlipped { return YES; }
@end

@interface AshoreChromeView () {
	NSTrackingArea *_trackingArea;
	BOOL _hoverCTA;
}
@end

@implementation AshoreChromeView

- (BOOL)isFlipped { return YES; }

- (BOOL)dark { return isDark(self.effectiveAppearance); }

- (void)viewDidChangeEffectiveAppearance {
	[self setNeedsDisplay:YES];
}

- (NSDictionary *)activeModel {
	return self.activeTab == AshoreTabK8s ? self.k8sModel : self.model;
}

- (NSRect)segmentContainerRect {
	return NSMakeRect(kWidth - kPad - kSegW, kPad, kSegW, kSegH);
}

- (NSRect)dockerSegmentRect {
	NSRect r = [self segmentContainerRect];
	return NSMakeRect(NSMinX(r), NSMinY(r), kSegDockerW, kSegH);
}

- (NSRect)k8sSegmentRect {
	NSRect r = [self segmentContainerRect];
	return NSMakeRect(NSMinX(r) + kSegDockerW, NSMinY(r), kSegK8sW, kSegH);
}

- (NSRect)ctaRect {
	NSDictionary *active = [self activeModel];
	NSString *state = [active[@"state"] isKindOfClass:[NSString class]] ? active[@"state"] : @"stopped";
	if ([state isEqualToString:@"running"]) {
		return NSZeroRect;
	}
	CGFloat top = kPad + kHeader + errorSectionHeight(active) + kAfterHeader;
	if ([state isEqualToString:@"starting"]) {
		return NSMakeRect(kWidth - kPad - 72, top + 8, 72, 20);
	}
	return NSMakeRect(kWidth - kPad - 100, top + 5, 100, 26);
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

- (void)mouseMoved:(NSEvent *)event {
	NSPoint pt = [self convertPoint:event.locationInWindow fromView:nil];
	NSRect cta = [self ctaRect];
	BOOL nextHover = !NSIsEmptyRect(cta) && NSPointInRect(pt, cta);
	if (nextHover != _hoverCTA) {
		_hoverCTA = nextHover;
		[self setNeedsDisplay:YES];
	}
}

- (void)mouseExited:(NSEvent *)event {
	(void)event;
	if (_hoverCTA) {
		_hoverCTA = NO;
		[self setNeedsDisplay:YES];
	}
}

- (void)drawRect:(NSRect)dirty {
	(void)dirty;
	NSDictionary *active = [self activeModel];
	NSString *state = [active[@"state"] isKindOfClass:[NSString class]] ? active[@"state"] : @"stopped";
	NSString *err = modelError(active);

	self.accessibilityRole = NSAccessibilityStaticTextRole;
	self.accessibilityLabel = self.activeTab == AshoreTabK8s ? @"Ashore Kubernetes" : @"Ashore Docker";
	self.accessibilityValue = err != nil ? [NSString stringWithFormat:@"%@: %@", state, err] : state;

	[self drawHeader];
	if (err != nil) {
		[self drawErrorBanner:err isK8s:(self.activeTab == AshoreTabK8s)];
	}
	CGFloat top = kPad + kHeader + errorSectionHeight(active) + kAfterHeader;
	if (![state isEqualToString:@"running"]) {
		[self drawEmptyState:state atY:top];
		return;
	}
	if (self.activeTab == AshoreTabK8s) {
		[self drawK8sAggregateAtY:top];
	} else {
		[self drawDockerAggregateAtY:top];
	}
}

- (void)drawHeader {
	BOOL dark = [self dark];
	drawText(@"Ashore", NSMakeRect(kPad, kPad + 2, 110, 18),
		 [NSFont systemFontOfSize:13 weight:NSFontWeightSemibold], NSColor.labelColor,
		 NSTextAlignmentLeft);

	// Segmented pill switcher: [ ● Docker | ● K8s ]
	NSRect outer = [self segmentContainerRect];
	NSBezierPath *bg = [NSBezierPath bezierPathWithRoundedRect:outer xRadius:kSegH / 2.0 yRadius:kSegH / 2.0];
	[[NSColor colorWithWhite:dark ? 1.0 : 0.0 alpha:dark ? 0.08 : 0.06] setFill];
	[bg fill];
	NSBezierPath *border = [NSBezierPath bezierPathWithRoundedRect:NSInsetRect(outer, 0.5, 0.5)
							       xRadius:(kSegH - 1) / 2.0
							       yRadius:(kSegH - 1) / 2.0];
	border.lineWidth = 0.75;
	[[NSColor colorWithWhite:dark ? 1.0 : 0.0 alpha:dark ? 0.14 : 0.10] setStroke];
	[border stroke];

	NSRect activeRect = self.activeTab == AshoreTabK8s ? [self k8sSegmentRect] : [self dockerSegmentRect];
	NSRect pill = NSInsetRect(activeRect, 2, 2);
	NSBezierPath *pillPath = [NSBezierPath bezierPathWithRoundedRect:pill xRadius:NSHeight(pill) / 2.0 yRadius:NSHeight(pill) / 2.0];
	if (dark) {
		[[NSColor colorWithWhite:1.0 alpha:0.18] setFill];
	} else {
		[[NSColor colorWithWhite:1.0 alpha:0.88] setFill];
	}
	[pillPath fill];

	[self drawSegmentLabel:@"Docker"
			inRect:[self dockerSegmentRect]
		      dotColor:statusDotColor(self.model)
			active:(self.activeTab == AshoreTabDocker)];
	[self drawSegmentLabel:@"K8s"
			inRect:[self k8sSegmentRect]
		      dotColor:statusDotColor(self.k8sModel)
			active:(self.activeTab == AshoreTabK8s)];
}

- (void)drawSegmentLabel:(NSString *)title inRect:(NSRect)rect dotColor:(NSColor *)dotColor active:(BOOL)active {
	NSFont *font = [NSFont systemFontOfSize:11 weight:active ? NSFontWeightSemibold : NSFontWeightMedium];
	CGFloat textW = ceil([title sizeWithAttributes:@{NSFontAttributeName: font}].width);
	CGFloat dotD = 6.0;
	CGFloat gap = 5.0;
	CGFloat contentW = dotD + gap + textW;
	CGFloat startX = NSMinX(rect) + floor((NSWidth(rect) - contentW) / 2.0);
	CGFloat dotY = NSMinY(rect) + floor((NSHeight(rect) - dotD) / 2.0);
	[dotColor setFill];
	[[NSBezierPath bezierPathWithOvalInRect:NSMakeRect(startX, dotY, dotD, dotD)] fill];

	NSColor *textColor = active ? NSColor.labelColor : NSColor.secondaryLabelColor;
	drawText(title, NSMakeRect(startX + dotD + gap, NSMinY(rect) + 3.5, textW + 2, 15),
		 font, textColor, NSTextAlignmentLeft);
}

- (void)drawEmptyState:(NSString *)state atY:(CGFloat)y {
	BOOL dark = [self dark];
	BOOL isK8s = (self.activeTab == AshoreTabK8s);
	BOOL starting = [state isEqualToString:@"starting"];

	if (starting) {
		[NSColor.systemOrangeColor setFill];
		[[NSBezierPath bezierPathWithOvalInRect:NSMakeRect(kPad, y + 14.5, 7, 7)] fill];
		NSString *label = isK8s ? @"Starting Kubernetes…" : @"Starting Docker engine…";
		drawText(label, NSMakeRect(kPad + 14, y + 10, kWidth - 2 * kPad - 90, 16),
			 [NSFont systemFontOfSize:12 weight:NSFontWeightMedium], NSColor.labelColor, NSTextAlignmentLeft);

		NSRect link = [self ctaRect];
		drawText(@"Open log", NSMakeRect(NSMinX(link), NSMinY(link) + 3, NSWidth(link), 14),
			 [NSFont systemFontOfSize:11 weight:NSFontWeightMedium],
			 _hoverCTA ? NSColor.labelColor : NSColor.secondaryLabelColor,
			 NSTextAlignmentRight);
		return;
	}

	NSString *label = isK8s ? @"Kubernetes is stopped" : @"Docker is stopped";
	drawText(label, NSMakeRect(kPad, y + 10, kWidth - 2 * kPad - 110, 16),
		 [NSFont systemFontOfSize:12], NSColor.secondaryLabelColor, NSTextAlignmentLeft);

	NSRect btn = [self ctaRect];
	NSBezierPath *bg = [NSBezierPath bezierPathWithRoundedRect:btn xRadius:13 yRadius:13];
	NSColor *accent = NSColor.systemBlueColor;
	CGFloat fillAlpha = _hoverCTA ? (dark ? 0.42 : 0.28) : (dark ? 0.28 : 0.18);
	[[accent colorWithAlphaComponent:fillAlpha] setFill];
	[bg fill];
	NSBezierPath *border = [NSBezierPath bezierPathWithRoundedRect:NSInsetRect(btn, 0.5, 0.5) xRadius:12.5 yRadius:12.5];
	border.lineWidth = 1;
	[[accent colorWithAlphaComponent:dark ? 0.60 : 0.45] setStroke];
	[border stroke];

	NSString *ctaTitle = isK8s ? @"Start K8s" : @"Start Docker";
	drawText(ctaTitle, NSMakeRect(NSMinX(btn), NSMinY(btn) + 5.5, NSWidth(btn), 15),
		 [NSFont systemFontOfSize:11.5 weight:NSFontWeightSemibold],
		 NSColor.labelColor, NSTextAlignmentCenter);
}

- (void)drawErrorBanner:(NSString *)msg isK8s:(BOOL)isK8s {
	NSRect rect = errorBannerRect([self activeModel]);
	if (NSIsEmptyRect(rect)) {
		return;
	}
	BOOL dark = [self dark];
	NSColor *accent = NSColor.systemRedColor;
	NSBezierPath *bg = [NSBezierPath bezierPathWithRoundedRect:rect xRadius:8 yRadius:8];
	[[accent colorWithAlphaComponent:dark ? 0.22 : 0.14] setFill];
	[bg fill];
	NSBezierPath *border = [NSBezierPath bezierPathWithRoundedRect:NSInsetRect(rect, 0.5, 0.5) xRadius:7.5 yRadius:7.5];
	border.lineWidth = 1;
	[[accent colorWithAlphaComponent:dark ? 0.45 : 0.30] setStroke];
	[border stroke];

	CGFloat textX = NSMinX(rect) + kErrorPadX;
	CGFloat textW = NSWidth(rect) - 2 * kErrorPadX;
	CGFloat msgH = errorMessageHeight(msg);
	NSRect msgRect = NSMakeRect(textX, NSMinY(rect) + kErrorPadY, textW, msgH);
	NSMutableParagraphStyle *style = [[NSMutableParagraphStyle alloc] init];
	style.alignment = NSTextAlignmentLeft;
	style.lineBreakMode = NSLineBreakByWordWrapping;
	[msg drawWithRect:msgRect
		  options:NSStringDrawingUsesLineFragmentOrigin | NSStringDrawingTruncatesLastVisibleLine
	       attributes:@{
		       NSFontAttributeName: [NSFont systemFontOfSize:11.5 weight:NSFontWeightMedium],
		       NSForegroundColorAttributeName: NSColor.labelColor,
		       NSParagraphStyleAttributeName: style,
	       }
		  context:nil];

	CGFloat hintY = NSMaxY(msgRect) + kErrorHintGap;
	NSString *hint = isK8s ? @"Open k8s.log" : @"Open engine.log";
	drawText(hint, NSMakeRect(textX, hintY, textW, kErrorHintHeight),
		 [NSFont systemFontOfSize:10.5], NSColor.secondaryLabelColor, NSTextAlignmentLeft);
}

- (void)drawDockerAggregateAtY:(CGFloat)y {
	NSDictionary *total = self.model[@"total"];
	if (![total isKindOfClass:[NSDictionary class]]) {
		return;
	}
	BOOL dark = [self dark];
	NSFont *value = [NSFont monospacedDigitSystemFontOfSize:13 weight:NSFontWeightSemibold];
	NSFont *label = [NSFont systemFontOfSize:11];
	CGFloat fill = dark ? 0.28 : 0.20;
	CGFloat wash = dark ? 0.18 : 0.12;
	NSArray *specs = @[
		@{@"a": total[@"cpu"] ?: @"—", @"b": @"", @"label": @"CPU", @"h1": total[@"cpuH"] ?: @[], @"c1": cpuColor()},
		@{@"a": total[@"mem"] ?: @"—", @"b": @"", @"label": @"Memory", @"h1": total[@"memH"] ?: @[], @"c1": memColor()},
		@{
			@"a": arrow(@"↓ ", total[@"rx"]),
			@"b": arrow(@"↑ ", total[@"tx"]),
			@"label": @"Network",
			@"h1": total[@"rxH"] ?: @[],
			@"h2": total[@"txH"] ?: @[],
			@"c1": rxColor(),
			@"c2": txColor()
		},
	];
	CGFloat chartY = y + kValue * 2 + kLabel + 6;
	CGFloat labelY = chartY - kLabel - 2;
	for (NSUInteger i = 0; i < specs.count; i++) {
		NSDictionary *spec = specs[i];
		CGFloat x = colX((int)i);
		BOOL pair = [spec[@"b"] length] > 0;
		CGFloat ay = pair ? labelY - 2 * kValue : labelY - kValue;
		drawText(spec[@"a"], NSMakeRect(x, ay, kCol, kValue), value,
			 pair ? spec[@"c1"] : NSColor.labelColor, NSTextAlignmentRight);
		if (pair) {
			drawText(spec[@"b"], NSMakeRect(x, labelY - kValue, kCol, kValue), value, spec[@"c2"], NSTextAlignmentRight);
		}
		drawText(spec[@"label"], NSMakeRect(x, labelY, kCol, kLabel), label, NSColor.secondaryLabelColor, NSTextAlignmentRight);
		NSRect track = NSMakeRect(x, chartY, kCol, kChart);
		drawTrack(track, spec[@"c1"], wash);
		NSRect chart = NSInsetRect(track, 1, 4);
		NSArray *h1 = spec[@"h1"];
		NSArray *h2 = spec[@"h2"];
		double maxv = arrayMax(h1);
		double max2 = arrayMax(h2);
		if (max2 > maxv) {
			maxv = max2;
		}
		maxv = chartMax(maxv);
		drawSeries(h1, chart, spec[@"c1"], maxv, NO, fill, 1.6);
		if (h2 != nil) {
			drawSeries(h2, chart, spec[@"c2"], maxv, NO, 0, 1.4);
		}
	}
	NSFont *axis = [NSFont systemFontOfSize:10];
	CGFloat axisY = chartY + kChart + 3;
	drawText(@"5m", NSMakeRect(kPad, axisY, 36, kAxis), axis, NSColor.tertiaryLabelColor, NSTextAlignmentLeft);
	drawText(@"now", NSMakeRect(kWidth - kPad - 36, axisY, 36, kAxis), axis, NSColor.tertiaryLabelColor, NSTextAlignmentRight);
}

- (void)drawK8sAggregateAtY:(CGFloat)y {
	NSDictionary *km = self.k8sModel;
	if (![km isKindOfClass:[NSDictionary class]]) {
		return;
	}
	BOOL dark = [self dark];
	NSFont *value = [NSFont monospacedDigitSystemFontOfSize:13 weight:NSFontWeightSemibold];
	NSFont *subValue = [NSFont monospacedDigitSystemFontOfSize:11 weight:NSFontWeightMedium];
	NSFont *label = [NSFont systemFontOfSize:11];
	CGFloat fill = dark ? 0.28 : 0.20;
	CGFloat wash = dark ? 0.18 : 0.12;

	CGFloat chartY = y + kValue * 2 + kLabel + 6;
	CGFloat labelY = chartY - kLabel - 2;

	// Col 0: CPU
	NSString *cpu = [km[@"cpu"] isKindOfClass:[NSString class]] ? km[@"cpu"] : @"—";
	NSArray *cpuH = km[@"cpuH"];
	CGFloat x0 = colX(0);
	drawText(cpu, NSMakeRect(x0, labelY - kValue, kCol, kValue), value, NSColor.labelColor, NSTextAlignmentRight);
	drawText(@"CPU", NSMakeRect(x0, labelY, kCol, kLabel), label, NSColor.secondaryLabelColor, NSTextAlignmentRight);
	NSRect cpuTrack = NSMakeRect(x0, chartY, kCol, kChart);
	drawTrack(cpuTrack, cpuColor(), wash);
	drawSeries(cpuH, NSInsetRect(cpuTrack, 1, 4), cpuColor(), chartMax(arrayMax(cpuH)), NO, fill, 1.6);

	// Col 1: Memory
	NSString *mem = [km[@"mem"] isKindOfClass:[NSString class]] ? km[@"mem"] : @"—";
	NSArray *memH = km[@"memH"];
	CGFloat x1 = colX(1);
	drawText(mem, NSMakeRect(x1, labelY - kValue, kCol, kValue), value, NSColor.labelColor, NSTextAlignmentRight);
	drawText(@"Memory", NSMakeRect(x1, labelY, kCol, kLabel), label, NSColor.secondaryLabelColor, NSTextAlignmentRight);
	NSRect memTrack = NSMakeRect(x1, chartY, kCol, kChart);
	drawTrack(memTrack, memColor(), wash);
	drawSeries(memH, NSInsetRect(memTrack, 1, 4), memColor(), chartMax(arrayMax(memH)), NO, fill, 1.6);

	// Col 2: Pods ready ratio + k3s version
	NSInteger readyPods = [km[@"readyPods"] isKindOfClass:[NSNumber class]] ? [km[@"readyPods"] integerValue] : 0;
	NSInteger totalPods = [km[@"totalPods"] isKindOfClass:[NSNumber class]] ? [km[@"totalPods"] integerValue] : 0;
	NSString *ver = [km[@"version"] isKindOfClass:[NSString class]] ? km[@"version"] : @"";
	NSString *podsText = [NSString stringWithFormat:@"%ld / %ld", (long)readyPods, (long)totalPods];

	CGFloat x2 = colX(2);
	if (ver.length > 0) {
		drawText(podsText, NSMakeRect(x2, labelY - 2 * kValue, kCol, kValue), value, NSColor.labelColor, NSTextAlignmentRight);
		drawText(ver, NSMakeRect(x2, labelY - kValue + 1, kCol, kValue), subValue, rxColor(), NSTextAlignmentRight);
	} else {
		drawText(podsText, NSMakeRect(x2, labelY - kValue, kCol, kValue), value, NSColor.labelColor, NSTextAlignmentRight);
	}
	drawText(@"Pods", NSMakeRect(x2, labelY, kCol, kLabel), label, NSColor.secondaryLabelColor, NSTextAlignmentRight);

	NSRect podTrack = NSMakeRect(x2, chartY, kCol, kChart);
	BOOL allReady = totalPods > 0 && readyPods >= totalPods;
	NSColor *podTint = (totalPods == 0) ? rxColor() : (allReady ? NSColor.systemGreenColor : NSColor.systemOrangeColor);
	drawTrack(podTrack, podTint, wash);

	// Ready progress bar + status pill inside track
	CGFloat barPad = 7;
	NSRect barBg = NSMakeRect(NSMinX(podTrack) + barPad, NSMaxY(podTrack) - 9, NSWidth(podTrack) - 2 * barPad, 4);
	[[NSColor colorWithWhite:dark ? 1.0 : 0.0 alpha:dark ? 0.14 : 0.10] setFill];
	[[NSBezierPath bezierPathWithRoundedRect:barBg xRadius:2 yRadius:2] fill];
	if (totalPods > 0 && readyPods > 0) {
		CGFloat frac = MIN(1.0, (CGFloat)readyPods / (CGFloat)totalPods);
		NSRect barFill = NSMakeRect(NSMinX(barBg), NSMinY(barBg), MAX(4, NSWidth(barBg) * frac), NSHeight(barBg));
		[podTint setFill];
		[[NSBezierPath bezierPathWithRoundedRect:barFill xRadius:2 yRadius:2] fill];
	}

	NSString *badge = (totalPods == 0) ? @"Idle" : (allReady ? @"Ready" : @"Degraded");
	drawText(badge, NSMakeRect(NSMinX(podTrack) + 4, NSMinY(podTrack) + 5, NSWidth(podTrack) - 8, 14),
		 [NSFont systemFontOfSize:10.5 weight:NSFontWeightSemibold],
		 podTint, NSTextAlignmentCenter);

	NSFont *axis = [NSFont systemFontOfSize:10];
	CGFloat axisY = chartY + kChart + 3;
	drawText(@"5m", NSMakeRect(kPad, axisY, 36, kAxis), axis, NSColor.tertiaryLabelColor, NSTextAlignmentLeft);
	drawText(@"now", NSMakeRect(kWidth - kPad - 36, axisY, 36, kAxis), axis, NSColor.tertiaryLabelColor, NSTextAlignmentRight);
}

- (BOOL)isAccessibilityElement { return YES; }

- (BOOL)acceptsFirstMouse:(NSEvent *)event {
	(void)event;
	return YES;
}

- (void)resetCursorRects {
	[super resetCursorRects];
	[self addCursorRect:[self segmentContainerRect] cursor:[NSCursor pointingHandCursor]];
	NSRect banner = errorBannerRect([self activeModel]);
	if (!NSIsEmptyRect(banner)) {
		[self addCursorRect:banner cursor:[NSCursor pointingHandCursor]];
	}
	NSRect cta = [self ctaRect];
	if (!NSIsEmptyRect(cta)) {
		[self addCursorRect:cta cursor:[NSCursor pointingHandCursor]];
	}
}

- (void)mouseDown:(NSEvent *)event {
	NSPoint pt = [self convertPoint:event.locationInWindow fromView:nil];

	if (NSPointInRect(pt, [self dockerSegmentRect])) {
		if (self.onSelectTab != nil) {
			self.onSelectTab(AshoreTabDocker);
		}
		return;
	}
	if (NSPointInRect(pt, [self k8sSegmentRect])) {
		if (self.onSelectTab != nil) {
			self.onSelectTab(AshoreTabK8s);
		}
		return;
	}

	NSDictionary *active = [self activeModel];
	NSRect banner = errorBannerRect(active);
	if (!NSIsEmptyRect(banner) && NSPointInRect(pt, banner)) {
		openLogFile(self.activeTab == AshoreTabK8s ? @"k8s.log" : @"engine.log");
		ashoreClosePanel();
		return;
	}

	NSRect cta = [self ctaRect];
	if (!NSIsEmptyRect(cta) && NSPointInRect(pt, cta)) {
		NSString *state = [active[@"state"] isKindOfClass:[NSString class]] ? active[@"state"] : @"stopped";
		if ([state isEqualToString:@"starting"]) {
			openLogFile(self.activeTab == AshoreTabK8s ? @"k8s.log" : @"engine.log");
			ashoreClosePanel();
		} else if (self.activeTab == AshoreTabK8s) {
			ashoreOnK8sStart();
		} else {
			ashoreOnStart();
		}
		return;
	}

	[super mouseDown:event];
}

@end

@implementation AshorePanel

- (BOOL)isFlipped { return YES; }

- (instancetype)initWithFrame:(NSRect)frame {
	self = [super initWithFrame:frame];
	if (self == nil) {
		return nil;
	}
	// Liquid Glass behind everything, matching native popovers. The clear
	// style keeps the desktop visible through the panel; the glass wraps the
	// content through contentView and the panel layer clips the corners.
	self.material = [[NSGlassEffectView alloc] initWithFrame:frame];
	self.material.cornerRadius = 16;
	self.material.style = NSGlassEffectViewStyleClear;
	// Dark scrim under the clear glass so white text stays legible over any
	// wallpaper or window showing through (the HUD pattern).
	self.material.tintColor = [NSColor colorWithWhite:0 alpha:0.30];
	self.inner = [[AshoreFlippedView alloc] initWithFrame:frame];
	self.material.contentView = self.inner;
	[self addSubview:self.material];

	self.chrome = [[AshoreChromeView alloc] initWithFrame:frame];
	__weak typeof(self) weakSelf = self;
	self.chrome.onSelectTab = ^(AshoreTab tab) {
		AshorePanel *strongSelf = weakSelf;
		if (strongSelf == nil) {
			return;
		}
		[strongSelf selectTab:tab byUser:YES];
		if (gWindow.visible) {
			ashorePlaceWindow();
		}
	};
	[self.inner addSubview:self.chrome];

	self.rowsView = [[AshoreRowsView alloc] initWithFrame:NSZeroRect];
	self.podsView = [[AshorePodsView alloc] initWithFrame:NSZeroRect];
	self.podsView.onToggleSystem = ^{
		AshorePanel *strongSelf = weakSelf;
		if (strongSelf == nil) {
			return;
		}
		strongSelf.showSystemPods = !strongSelf.showSystemPods;
		[strongSelf relayout];
		if (gWindow.visible) {
			ashorePlaceWindow();
		}
	};

	self.scroll = [[NSScrollView alloc] initWithFrame:NSZeroRect];
	self.scroll.hasVerticalScroller = YES;
	self.scroll.drawsBackground = NO;
	self.scroll.hidden = YES;
	self.scroll.documentView = self.rowsView;
	[self.inner addSubview:self.scroll];

	self.wantsLayer = YES;
	self.layer.cornerRadius = 16;
	self.layer.masksToBounds = YES;
	return self;
}

- (void)selectTab:(AshoreTab)tab byUser:(BOOL)byUser {
	if (byUser) {
		self.userSelectedTab = YES;
	}
	if (self.activeTab == tab) {
		return;
	}
	self.activeTab = tab;
	[self relayout];
}

- (void)autoSelectTabIfNeeded {
	if (self.userSelectedTab) {
		return;
	}
	BOOL dockerLive = stateIsLive(self.model);
	BOOL k8sLive = stateIsLive(self.k8sModel);
	AshoreTab desired = (!dockerLive && k8sLive) ? AshoreTabK8s : AshoreTabDocker;
	if (self.activeTab != desired) {
		self.activeTab = desired;
		[self relayout];
	}
}

- (void)applyJSONString:(NSString *)json {
	if (json == nil) {
		return;
	}
	NSData *data = [json dataUsingEncoding:NSUTF8StringEncoding];
	if (data == nil) {
		return;
	}
	id obj = [NSJSONSerialization JSONObjectWithData:data options:0 error:nil];
	if (![obj isKindOfClass:[NSDictionary class]]) {
		return;
	}
	self.model = obj;
	[self autoSelectTabIfNeeded];
	[self relayout];
}

- (void)applyK8sPanelJSONString:(NSString *)json {
	if (json == nil) {
		return;
	}
	NSData *data = [json dataUsingEncoding:NSUTF8StringEncoding];
	if (data == nil) {
		return;
	}
	id obj = [NSJSONSerialization JSONObjectWithData:data options:0 error:nil];
	if (![obj isKindOfClass:[NSDictionary class]]) {
		return;
	}
	self.k8sModel = obj;
	[self autoSelectTabIfNeeded];
	[self relayout];
}

- (void)relayout {
	BOOL dockerRunning = [self.model[@"state"] isEqualToString:@"running"];
	NSArray *rows = self.model[@"rows"];
	self.rowsView.rows = dockerRunning && [rows isKindOfClass:[NSArray class]] ? rows : @[];

	BOOL k8sRunning = [self.k8sModel[@"state"] isEqualToString:@"running"];
	NSArray *pods = self.k8sModel[@"pods"];
	NSArray *services = self.k8sModel[@"services"];
	id netEn = self.k8sModel[@"netEnabled"];
	self.podsView.showSystem = self.showSystemPods;
	self.podsView.netEnabled = k8sRunning && [netEn isKindOfClass:[NSNumber class]] && [netEn boolValue];
	self.podsView.services = k8sRunning && [services isKindOfClass:[NSArray class]] ? services : @[];
	self.podsView.pods = k8sRunning && [pods isKindOfClass:[NSArray class]] ? pods : @[];

	CGFloat h = panelHeightForTab(self.model, self.k8sModel, self.activeTab, self.showSystemPods);
	self.frame = NSMakeRect(0, 0, kWidth, h);
	self.material.frame = self.bounds;
	self.inner.frame = self.bounds;
	self.chrome.frame = self.bounds;
	self.chrome.model = self.model;
	self.chrome.k8sModel = self.k8sModel;
	self.chrome.activeTab = self.activeTab;
	[self.chrome setNeedsDisplay:YES];
	[self.window invalidateCursorRectsForView:self.chrome];

	NSDictionary *active = self.activeTab == AshoreTabK8s ? self.k8sModel : self.model;
	BOOL activeRunning = [active[@"state"] isEqualToString:@"running"];
	CGFloat scrollTop = kPad + kHeader + errorSectionHeight(active) + kAfterHeader + kAgg + 8;
	self.scroll.hidden = !activeRunning;
	if (activeRunning) {
		NSView *doc = self.activeTab == AshoreTabK8s ? (NSView *)self.podsView : (NSView *)self.rowsView;
		if (self.scroll.documentView != doc) {
			self.scroll.documentView = doc;
		}
		self.scroll.frame = NSMakeRect(0, scrollTop, kWidth, MAX(0, h - scrollTop));
		if (self.activeTab == AshoreTabK8s) {
			self.podsView.frame = NSMakeRect(0, 0, kWidth, podsContentHeight(self.k8sModel, self.showSystemPods));
			[self.podsView setNeedsDisplay:YES];
			[self.window invalidateCursorRectsForView:self.podsView];
		} else {
			self.rowsView.frame = NSMakeRect(0, 0, kWidth, rowsContentHeight(self.model));
			[self.rowsView setNeedsDisplay:YES];
		}
	}
}

- (void)startStop:(id)sender {
	(void)sender;
	NSString *state = self.model[@"state"];
	if ([state isEqualToString:@"running"] || [state isEqualToString:@"starting"]) {
		ashoreOnStop();
	} else {
		ashoreOnStart();
	}
}

- (void)restart:(id)sender {
	(void)sender;
	ashoreOnRestart();
}

- (void)quit:(id)sender {
	(void)sender;
	ashoreOnQuit();
}

- (NSImage *)barImage {
	BOOL live = stateIsLive(self.model) || stateIsLive(self.k8sModel);
	BOOL alert = modelError(self.model) != nil || modelError(self.k8sModel) != nil;
	NSImage *image = [NSImage imageWithSize:NSMakeSize(18, 18) flipped:NO drawingHandler:^BOOL(NSRect dst) {
		(void)dst;
		drawAshoreMark(NSMakeRect(0, 0, 18, 18), live, alert);
		return YES;
	}];
	image.template = YES;
	return image;
}

@end
