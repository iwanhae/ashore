#import <Cocoa/Cocoa.h>
#import "panel.h"

static const CGFloat kWidth = 360;
static const CGFloat kPad = 16;
static const CGFloat kGap = 12;
static const CGFloat kCol = (kWidth - 2 * kPad - 2 * kGap) / 3.0;
static const CGFloat kHeader = 18;
static const CGFloat kAfterHeader = 12;
static const CGFloat kValue = 15;
static const CGFloat kLabel = 13;
static const CGFloat kChart = 32;
static const CGFloat kAxis = 16;
static const CGFloat kAgg = kValue * 2 + kLabel + 6 + kChart + kAxis;
static const CGFloat kRowName = 16;
static const CGFloat kRowValues = 28;
static const CGFloat kRowChart = 18;
static const CGFloat kRowGap = 10;
static const CGFloat kRow = kRowName + kRowValues + kRowChart + kRowGap;
// The rows viewport never grows past this; extra rows scroll.
static const CGFloat kRowsMax = 400;

static BOOL isDark(NSAppearance *appearance) {
	NSAppearanceName name = [appearance bestMatchFromAppearancesWithNames:@[
		NSAppearanceNameAqua, NSAppearanceNameDarkAqua
	]];
	return [name isEqualToString:NSAppearanceNameDarkAqua];
}

// Series colors follow the system palette so strokes stay vibrant and legible
// on the translucent material and adapt to dark mode and contrast settings.
static NSColor *cpuColor(void) { return NSColor.systemBlueColor; }
static NSColor *memColor(void) { return NSColor.systemGreenColor; }
static NSColor *rxColor(void) { return NSColor.systemTealColor; }
static NSColor *txColor(void) { return NSColor.systemOrangeColor; }

static double chartMax(double m) {
	if (m < 1e-9) {
		return 1;
	}
	return m * 1.2;
}

static double arrayMax(NSArray *hist) {
	double m = 0;
	if (![hist isKindOfClass:[NSArray class]]) {
		return 0;
	}
	for (id v in hist) {
		if (![v isKindOfClass:[NSNumber class]]) {
			continue;
		}
		double d = [v doubleValue];
		if (d > m) {
			m = d;
		}
	}
	return m;
}

static void closeArea(NSBezierPath *area, NSPoint last, CGFloat baseline) {
	[area lineToPoint:NSMakePoint(last.x, baseline)];
	[area closePath];
}

// drawSeries strokes one history. fillAlpha above zero paints under the line,
// which the menu-bar template image skips so the spark stays a hairline.
static void drawSeries(NSArray *hist, NSRect rect, NSColor *color, double maxv, BOOL yUp, CGFloat fillAlpha, CGFloat lineWidth) {
	if (![hist isKindOfClass:[NSArray class]] || hist.count == 0 || maxv <= 0) {
		return;
	}
	NSBezierPath *stroke = [NSBezierPath bezierPath];
	stroke.lineWidth = lineWidth;
	stroke.lineJoinStyle = NSLineJoinStyleRound;
	stroke.lineCapStyle = NSLineCapStyleRound;
	NSBezierPath *area = fillAlpha > 0 ? [NSBezierPath bezierPath] : nil;
	BOOL pen = NO;
	NSUInteger seg = 0;
	NSUInteger drawn = 0;
	NSPoint last = NSZeroPoint;
	NSPoint segStart = NSZeroPoint;
	CGFloat baseline = yUp ? NSMinY(rect) + 0.5 : NSMaxY(rect) - 0.5;
	NSUInteger n = hist.count;
	for (NSUInteger i = 0; i < n; i++) {
		id v = hist[i];
		if (![v isKindOfClass:[NSNumber class]]) {
			if (pen && seg >= 2 && area != nil && last.x - segStart.x >= 8) {
				closeArea(area, last, baseline);
			}
			pen = NO;
			seg = 0;
			continue;
		}
		double d = [v doubleValue];
		if (d < 0) {
			d = 0;
		}
		if (d > maxv) {
			d = maxv;
		}
		CGFloat x = NSMinX(rect) + ((CGFloat)i + 0.5) / (CGFloat)n * NSWidth(rect);
		CGFloat y = yUp ? NSMinY(rect) + (d / maxv) * NSHeight(rect)
				: NSMaxY(rect) - (d / maxv) * NSHeight(rect);
		last = NSMakePoint(x, y);
		drawn++;
		seg++;
		if (!pen) {
			segStart = last;
			[stroke moveToPoint:last];
			if (area != nil) {
				[area moveToPoint:NSMakePoint(x, baseline)];
				[area lineToPoint:last];
			}
			pen = YES;
		} else {
			[stroke lineToPoint:last];
			[area lineToPoint:last];
		}
	}
	if (pen && seg >= 2 && area != nil && last.x - segStart.x >= 8) {
		closeArea(area, last, baseline);
	}
	if (area != nil) {
		[[color colorWithAlphaComponent:fillAlpha] setFill];
		[area fill];
	}
	[color setStroke];
	[stroke stroke];
	if (drawn == 1) {
		[color setFill];
		[[NSBezierPath bezierPathWithOvalInRect:NSMakeRect(last.x - 1.1, last.y - 1.1, 2.2, 2.2)] fill];
	}
}

static void drawText(NSString *s, NSRect rect, NSFont *font, NSColor *color, NSTextAlignment align) {
	if (s == nil) {
		s = @"";
	}
	NSMutableParagraphStyle *style = [[NSMutableParagraphStyle alloc] init];
	style.alignment = align;
	style.lineBreakMode = NSLineBreakByTruncatingTail;
	[s drawInRect:rect withAttributes:@{
		NSFontAttributeName: font,
		NSForegroundColorAttributeName: color,
		NSParagraphStyleAttributeName: style,
	}];
}

static NSString *arrow(NSString *prefix, NSString *value) {
	if (value == nil || [value isEqualToString:@"—"] || value.length == 0) {
		return @"—";
	}
	return [prefix stringByAppendingString:value];
}

static CGFloat colX(int i) { return kPad + i * (kCol + kGap); }

// Forwarded host ports render as ":9001 :8025"; beyond three, "+N" marks the rest.
static NSString *portBadge(NSArray *ports) {
	if (![ports isKindOfClass:[NSArray class]] || ports.count == 0) {
		return nil;
	}
	NSMutableArray *parts = [NSMutableArray array];
	NSUInteger show = ports.count <= 3 ? ports.count : 2;
	for (NSUInteger i = 0; i < show; i++) {
		id v = ports[i];
		if (![v isKindOfClass:[NSNumber class]] || [v unsignedShortValue] == 0) {
			continue;
		}
		[parts addObject:[NSString stringWithFormat:@":%@", v]];
	}
	if (ports.count > show) {
		[parts addObject:[NSString stringWithFormat:@"+%lu", (unsigned long)(ports.count - show)]];
	}
	if (parts.count == 0) {
		return nil;
	}
	return [parts componentsJoinedByString:@" "];
}

// One fluke. The tips are the high outer points, the trailing edge falls
// into a notch, and a short peduncle crosses the water line.
static NSBezierPath *flukeMark(CGFloat x, CGFloat y) {
	NSBezierPath *fluke = [NSBezierPath bezierPath];
	[fluke moveToPoint:NSMakePoint(x + 0.55, y + 14.15)];
	[fluke lineToPoint:NSMakePoint(x + 1.35, y + 14.85)];
	[fluke curveToPoint:NSMakePoint(x + 7.15, y + 12.55)
		controlPoint1:NSMakePoint(x + 3.3, y + 13.15)
		controlPoint2:NSMakePoint(x + 5.5, y + 12.35)];
	[fluke lineToPoint:NSMakePoint(x + 9.0, y + 9.85)];
	[fluke lineToPoint:NSMakePoint(x + 10.85, y + 12.55)];
	[fluke curveToPoint:NSMakePoint(x + 16.65, y + 14.85)
		controlPoint1:NSMakePoint(x + 12.5, y + 12.35)
		controlPoint2:NSMakePoint(x + 14.7, y + 13.15)];
	[fluke lineToPoint:NSMakePoint(x + 17.45, y + 14.15)];
	[fluke curveToPoint:NSMakePoint(x + 11.35, y + 6.55)
		controlPoint1:NSMakePoint(x + 16.15, y + 9.4)
		controlPoint2:NSMakePoint(x + 13.55, y + 6.7)];
	[fluke lineToPoint:NSMakePoint(x + 11.05, y + 2.55)];
	[fluke lineToPoint:NSMakePoint(x + 6.95, y + 2.55)];
	[fluke lineToPoint:NSMakePoint(x + 6.65, y + 6.55)];
	[fluke curveToPoint:NSMakePoint(x + 0.55, y + 14.15)
		controlPoint1:NSMakePoint(x + 4.45, y + 6.7)
		controlPoint2:NSMakePoint(x + 1.85, y + 9.4)];
	[fluke closePath];
	return fluke;
}

// Filled while the engine is up, outlined when it is stopped.
static void drawAshoreMark(NSRect rect, BOOL live) {
	CGFloat x = NSMinX(rect);
	CGFloat y = NSMinY(rect);
	NSColor *ink = [NSColor colorWithWhite:0 alpha:live ? 1 : 0.55];
	[ink set];

	NSBezierPath *fluke = flukeMark(x, y);
	if (live) {
		[fluke fill];
	} else {
		fluke.lineWidth = 1.2;
		fluke.lineJoinStyle = NSLineJoinStyleRound;
		fluke.lineCapStyle = NSLineCapStyleRound;
		[fluke stroke];
	}

	NSBezierPath *surface = [NSBezierPath bezierPath];
	surface.lineWidth = live ? 1.35 : 1.15;
	surface.lineCapStyle = NSLineCapStyleRound;
	CGFloat water = y + 4.15;
	[surface moveToPoint:NSMakePoint(x + 0.7, water)];
	[surface lineToPoint:NSMakePoint(x + 6.15, water)];
	[surface moveToPoint:NSMakePoint(x + 11.85, water)];
	[surface lineToPoint:NSMakePoint(x + 17.3, water)];
	[surface stroke];
}

// The track carries a wash of its series color so each column reads as its
// metric even before the sparkline lands on it.
static void drawTrack(NSRect rect, NSColor *color, CGFloat alpha) {
	[[color colorWithAlphaComponent:alpha] setFill];
	[[NSBezierPath bezierPathWithRoundedRect:rect xRadius:4 yRadius:4] fill];
}

// rowsContentHeight is the drawn height of every row, or the empty-state line.
static CGFloat rowsContentHeight(NSDictionary *model) {
	NSArray *rows = model[@"rows"];
	NSUInteger n = [rows isKindOfClass:[NSArray class]] ? rows.count : 0;
	return n == 0 ? 20 : n * kRow;
}

// The rows viewport is the scrollable area below the aggregate charts.
static CGFloat rowsAreaHeight(NSDictionary *model) {
	if (![model[@"state"] isEqualToString:@"running"]) {
		return 0;
	}
	return MIN(rowsContentHeight(model), kRowsMax);
}

static CGFloat panelHeight(NSDictionary *model) {
	CGFloat h = kPad + kHeader + kPad;
	if ([model[@"state"] isEqualToString:@"running"]) {
		h += kAfterHeader + kAgg + 8 + rowsAreaHeight(model);
	}
	return h;
}
// AshoreRowsView draws every container row inside the scroll area.
@interface AshoreRowsView : NSView
@property(strong) NSArray *rows;
@end

@implementation AshoreRowsView

- (BOOL)isFlipped { return YES; }

- (BOOL)dark { return isDark(self.effectiveAppearance); }

- (void)viewDidChangeEffectiveAppearance {
	[self setNeedsDisplay:YES];
}

- (void)drawRect:(NSRect)dirty {
	NSArray *rows = self.rows;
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
	NSFont *badgeFont = [NSFont monospacedDigitSystemFontOfSize:11 weight:NSFontWeightMedium];
	for (NSUInteger i = 0; i < rows.count; i++) {
		NSDictionary *row = rows[i];
		if (![row isKindOfClass:[NSDictionary class]]) {
			continue;
		}
		CGFloat top = i * kRow;
		NSString *badge = portBadge(row[@"ports"]);
		CGFloat nameW = kWidth - 2 * kPad;
		if (badge != nil) {
			CGSize size = [badge sizeWithAttributes:@{NSFontAttributeName: badgeFont}];
			drawText(badge, NSMakeRect(kWidth - kPad - size.width, top, size.width + 2, kRowName),
				 badgeFont, NSColor.secondaryLabelColor, NSTextAlignmentRight);
			nameW = kWidth - 2 * kPad - size.width - 10;
		}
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

// VoiceOver reads one element per container row, name first.
- (NSArray *)accessibilityChildren {
	NSMutableArray *out = [NSMutableArray array];
	NSArray *rows = self.rows;
	if (![rows isKindOfClass:[NSArray class]]) {
		return out;
	}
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
		NSRect viewFrame = [self convertRect:NSMakeRect(0, i * kRow, kWidth, kRow) toView:nil];
		NSRect frame = self.window == nil ? viewFrame : [self.window convertRectToScreen:viewFrame];
		NSAccessibilityElement *el = [NSAccessibilityElement accessibilityElementWithRole:NSAccessibilityRowRole
										    frame:frame
										    label:label
										    parent:self];
		el.accessibilityValue = value;
		[out addObject:el];
	}
	return out;
}

@end

// Plain flipped container so subviews can use top-based frames inside glass.
@interface AshoreFlippedView : NSView
@end

@implementation AshoreFlippedView
- (BOOL)isFlipped { return YES; }
@end

// AshoreChromeView draws the header, the status dot, and the aggregate charts.
// It sits on the material above the scrolled rows.
@interface AshoreChromeView : NSView
@property(strong) NSDictionary *model;
@end

@implementation AshoreChromeView

- (BOOL)isFlipped { return YES; }

- (BOOL)dark { return isDark(self.effectiveAppearance); }

- (void)viewDidChangeEffectiveAppearance {
	[self setNeedsDisplay:YES];
}

- (void)drawRect:(NSRect)dirty {
	NSString *state = self.model[@"state"] ?: @"stopped";
	self.accessibilityRole = NSAccessibilityStaticTextRole;
	self.accessibilityLabel = @"Ashore";
	self.accessibilityValue = state;
	[self drawHeader:state];
	if (![state isEqualToString:@"running"]) {
		return;
	}
	CGFloat top = kPad + kHeader + kAfterHeader;
	[self drawAggregateAtY:top];
}

- (void)drawHeader:(NSString *)state {
	NSString *word = @"Stopped";
	NSColor *dot = NSColor.tertiaryLabelColor;
	if ([state isEqualToString:@"running"]) {
		word = @"Running";
		dot = NSColor.systemGreenColor;
	} else if ([state isEqualToString:@"starting"]) {
		word = @"Starting";
		dot = NSColor.systemOrangeColor;
	}
	NSRect mark = NSMakeRect(kPad, kPad + 5, 7, 7);
	[dot setFill];
	[[NSBezierPath bezierPathWithOvalInRect:mark] fill];
	drawText(@"Ashore", NSMakeRect(kPad + 14, kPad, 120, kHeader),
		 [NSFont systemFontOfSize:13 weight:NSFontWeightSemibold], NSColor.labelColor,
		 NSTextAlignmentLeft);
	drawText(word, NSMakeRect(kWidth - kPad - 90, kPad, 90, kHeader),
		 [NSFont systemFontOfSize:12], NSColor.secondaryLabelColor, NSTextAlignmentRight);
}

- (void)drawAggregateAtY:(CGFloat)y {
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

- (BOOL)isAccessibilityElement { return YES; }

@end

@interface AshorePanel : NSView
@property(strong) NSDictionary *model;
@property(strong) NSGlassEffectView *material;
@property(strong) AshoreFlippedView *inner;
@property(strong) AshoreChromeView *chrome;
@property(strong) NSScrollView *scroll;
@property(strong) AshoreRowsView *rowsView;
- (void)applyJSONString:(NSString *)json;
- (NSImage *)barImage;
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
	[self.inner addSubview:self.chrome];

	self.rowsView = [[AshoreRowsView alloc] initWithFrame:NSZeroRect];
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
	NSString *state = self.model[@"state"];
	BOOL running = [state isEqualToString:@"running"];
	NSArray *rows = self.model[@"rows"];
	self.rowsView.rows = running && [rows isKindOfClass:[NSArray class]] ? rows : @[];
	CGFloat h = panelHeight(self.model);
	self.frame = NSMakeRect(0, 0, kWidth, h);
	self.material.frame = self.bounds;
	self.chrome.frame = self.bounds;
	self.chrome.model = self.model;
	[self.chrome setNeedsDisplay:YES];
	CGFloat scrollTop = kPad + kHeader + kAfterHeader + kAgg + 8;
	self.scroll.hidden = !running;
	if (running) {
		// Rows run edge-to-edge and clip at the rounded panel bottom.
		self.scroll.frame = NSMakeRect(0, scrollTop, kWidth, h - scrollTop);
	}
	self.rowsView.frame = NSMakeRect(0, 0, kWidth, rowsContentHeight(self.model));
	[self.rowsView setNeedsDisplay:YES];
}

- (void)startStop:(id)sender {
	NSString *state = self.model[@"state"];
	if ([state isEqualToString:@"running"] || [state isEqualToString:@"starting"]) {
		ashoreOnStop();
	} else {
		ashoreOnStart();
	}
}

- (void)restart:(id)sender { ashoreOnRestart(); }

- (void)quit:(id)sender { ashoreOnQuit(); }

- (NSImage *)barImage {
	NSString *state = self.model[@"state"] ?: @"stopped";
	BOOL live = [state isEqualToString:@"running"] || [state isEqualToString:@"starting"];
	NSImage *image = [NSImage imageWithSize:NSMakeSize(18, 18) flipped:NO drawingHandler:^BOOL(NSRect dst) {
		(void)dst;
		drawAshoreMark(NSMakeRect(0, 0, 18, 18), live);
		return YES;
	}];
	image.template = YES;
	return image;
}

@end

static AshorePanel *gPanel;
static NSStatusItem *gItem;
static NSPanel *gWindow;
static id gLocalMonitor;
static id gGlobalMonitor;
static id gRightClickMonitor;

static void ensureApp(void) {
	[NSApplication sharedApplication];
	[NSApp setActivationPolicy:NSApplicationActivationPolicyAccessory];
}

static void closePanel(void) {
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

static void placeWindow(void) {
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
								if (event.window == gWindow || event.window == gItem.button.window) {
									return event;
								}
								closePanel();
								return event;
							      }];
	gGlobalMonitor = [NSEvent addGlobalMonitorForEventsMatchingMask:NSEventMaskLeftMouseDown | NSEventMaskRightMouseDown
								 handler:^(NSEvent *event) {
								   (void)event;
								   closePanel();
								 }];
}

static void showPanel(void) {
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
	placeWindow();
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
		placeWindow();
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
	if (gWindow.visible) {
		closePanel();
		return;
	}
	showPanel();
}
@end

static AshoreToggle *gToggle;

// The status item opens the panel on left click and a small menu with the
// engine actions on right click.
static void showContextMenu(void) {
	closePanel();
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

static void watchStatusItemRightClicks(void) {
	if (gRightClickMonitor != nil) {
		[NSEvent removeMonitor:gRightClickMonitor];
		gRightClickMonitor = nil;
	}
	gRightClickMonitor = [NSEvent addLocalMonitorForEventsMatchingMask:NSEventMaskRightMouseUp
								   handler:^NSEvent *(NSEvent *event) {
			if (event.window == gItem.button.window) {
				NSRect bounds = [gItem.button convertRect:gItem.button.bounds toView:nil];
				if (NSPointInRect(event.locationInWindow, bounds)) {
					showContextMenu();
					return nil;
				}
			}
			return event;
	      }];
}

void AshoreMenuInit(void) {
	@autoreleasepool {
		ensureApp();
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
		watchStatusItemRightClicks();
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

static int writePNG(AshorePanel *panel, NSString *path) {
	NSRect frame = panel.frame;
	if (frame.size.width < 1) {
		frame.size.width = kWidth;
	}
	if (frame.size.height < 1) {
		frame.size.height = 80;
	}
	panel.frame = frame;
	NSWindow *win = [[NSWindow alloc] initWithContentRect:frame
						     styleMask:NSWindowStyleMaskBorderless
						       backing:NSBackingStoreBuffered
							 defer:YES];
	win.releasedWhenClosed = NO;
	win.appearance = panel.appearance;
	[win setContentView:panel];
	[panel layoutSubtreeIfNeeded];
	NSBitmapImageRep *rep = [panel bitmapImageRepForCachingDisplayInRect:panel.bounds];
	if (rep == nil) {
		return 0;
	}
	[panel cacheDisplayInRect:panel.bounds toBitmapImageRep:rep];
	NSData *png = [rep representationUsingType:NSBitmapImageFileTypePNG properties:@{}];
	return [png writeToFile:path atomically:YES] ? 1 : 0;
}

int AshoreMenuRenderPNG(const char *json, const char *path, int dark) {
	if (json == NULL || path == NULL) {
		return 0;
	}
	@autoreleasepool {
		NSString *jsonStr = [NSString stringWithUTF8String:json];
		NSString *pathStr = [NSString stringWithUTF8String:path];
		if (jsonStr == nil || pathStr == nil) {
			return 0;
		}
		ensureApp();
		AshorePanel *panel = [[AshorePanel alloc] initWithFrame:NSMakeRect(0, 0, kWidth, 80)];
		panel.appearance = [NSAppearance appearanceNamed:dark ? NSAppearanceNameDarkAqua : NSAppearanceNameAqua];
		[panel applyJSONString:jsonStr];
		return writePNG(panel, pathStr);
	}
}

int AshoreMenuRenderBarPNG(const char *json, const char *path) {
	if (json == NULL || path == NULL) {
		return 0;
	}
	@autoreleasepool {
		NSString *jsonStr = [NSString stringWithUTF8String:json];
		NSString *pathStr = [NSString stringWithUTF8String:path];
		if (jsonStr == nil || pathStr == nil) {
			return 0;
		}
		ensureApp();
		AshorePanel *panel = [[AshorePanel alloc] initWithFrame:NSZeroRect];
		[panel applyJSONString:jsonStr];
		NSImage *image = [panel barImage];
		NSRect rect = NSMakeRect(0, 0, image.size.width, image.size.height);
		NSBitmapImageRep *rep = [[NSBitmapImageRep alloc] initWithBitmapDataPlanes:NULL
									    pixelsWide:(NSInteger)rect.size.width * 2
									    pixelsHigh:(NSInteger)rect.size.height * 2
									 bitsPerSample:8
								       samplesPerPixel:4
									      hasAlpha:YES
									      isPlanar:NO
									colorSpaceName:NSDeviceRGBColorSpace
									   bytesPerRow:0
									  bitsPerPixel:0];
		if (rep == nil) {
			return 0;
		}
		rep.size = rect.size;
		NSGraphicsContext *ctx = [NSGraphicsContext graphicsContextWithBitmapImageRep:rep];
		if (ctx == nil) {
			return 0;
		}
		[NSGraphicsContext saveGraphicsState];
		[NSGraphicsContext setCurrentContext:ctx];
		[[NSColor whiteColor] setFill];
		NSRectFill(rect);
		[image drawInRect:rect];
		[NSGraphicsContext restoreGraphicsState];
		NSData *png = [rep representationUsingType:NSBitmapImageFileTypePNG properties:@{}];
		return [png writeToFile:pathStr atomically:YES] ? 1 : 0;
	}
}
