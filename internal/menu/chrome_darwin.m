#import "panel_internal.h"

@implementation AshoreFlippedView
- (BOOL)isFlipped { return YES; }
@end

@implementation AshoreChromeView

- (BOOL)isFlipped { return YES; }

- (BOOL)dark { return isDark(self.effectiveAppearance); }

- (void)viewDidChangeEffectiveAppearance {
	[self setNeedsDisplay:YES];
}

- (void)drawRect:(NSRect)dirty {
	(void)dirty;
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
