#import <Cocoa/Cocoa.h>
#import "panel.h"

static const CGFloat kWidth = 440;
static const CGFloat kPad = 16;
static const CGFloat kGap = 12;
static const CGFloat kCol = 128;
static const CGFloat kTitle = 22;
static const CGFloat kAfterTitle = 14;
static const CGFloat kValue = 16;
static const CGFloat kLabel = 15;
static const CGFloat kChart = 40;
static const CGFloat kAxis = 16;
static const CGFloat kAgg = kValue * 2 + kLabel + 4 + kChart + kAxis;
static const CGFloat kRowName = 18;
static const CGFloat kRowValues = 32;
static const CGFloat kRowChart = 32;
static const CGFloat kRowGap = 8;
static const CGFloat kRow = kRowName + kRowValues + 4 + kRowChart + kRowGap;
static const CGFloat kButton = 28;

static NSColor *RGB(unsigned hex) {
	return [NSColor colorWithCalibratedRed:((hex >> 16) & 0xff) / 255.0
					 green:((hex >> 8) & 0xff) / 255.0
					  blue:(hex & 0xff) / 255.0
					 alpha:1];
}

static BOOL isDark(NSAppearance *appearance) {
	NSAppearanceName name = [appearance bestMatchFromAppearancesWithNames:@[
		NSAppearanceNameAqua, NSAppearanceNameDarkAqua
	]];
	return [name isEqualToString:NSAppearanceNameDarkAqua];
}

static NSColor *cpuColor(BOOL dark) { return dark ? RGB(0x7EB0D6) : RGB(0x1F4E79); }
static NSColor *memColor(BOOL dark) { return dark ? RGB(0x7DCAA4) : RGB(0x2F6F4E); }
static NSColor *rxColor(BOOL dark) { return dark ? RGB(0x8FB4D6) : RGB(0x3D5A80); }
static NSColor *txColor(BOOL dark) { return dark ? RGB(0xE4C98A) : RGB(0xC4A35A); }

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

static void strokeSeries(NSArray *hist, NSRect rect, NSColor *color, double maxv, BOOL yUp) {
	if (![hist isKindOfClass:[NSArray class]] || hist.count == 0 || maxv <= 0) {
		return;
	}
	NSBezierPath *path = [NSBezierPath bezierPath];
	path.lineWidth = 1.25;
	path.lineJoinStyle = NSLineJoinStyleRound;
	path.lineCapStyle = NSLineCapStyleRound;
	BOOL pen = NO;
	NSUInteger drawn = 0;
	NSPoint last = NSZeroPoint;
	NSUInteger n = hist.count;
	for (NSUInteger i = 0; i < n; i++) {
		id v = hist[i];
		if (![v isKindOfClass:[NSNumber class]]) {
			pen = NO;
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
		if (!pen) {
			[path moveToPoint:last];
			pen = YES;
		} else {
			[path lineToPoint:last];
		}
	}
	[color setStroke];
	[path stroke];
	if (drawn == 1) {
		[color setFill];
		[[NSBezierPath bezierPathWithOvalInRect:NSMakeRect(last.x - 1.25, last.y - 1.25, 2.5, 2.5)] fill];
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

static CGFloat panelHeight(NSDictionary *model) {
	NSString *state = model[@"state"];
	CGFloat h = kPad + kTitle + kAfterTitle + kButton + kPad + 8;
	if (![state isEqualToString:@"running"]) {
		return h;
	}
	h += kAgg + 8;
	NSArray *rows = model[@"rows"];
	NSUInteger n = [rows isKindOfClass:[NSArray class]] ? rows.count : 0;
	if (n == 0) {
		h += 22;
	} else {
		h += n * kRow;
	}
	if ([model[@"more"] integerValue] > 0) {
		h += 18;
	}
	return h;
}

@interface AshorePanel : NSView
@property(retain) NSDictionary *model;
@property(retain) NSButton *actionButton;
@property(retain) NSButton *quitButton;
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
	self.actionButton = [[NSButton alloc] initWithFrame:NSZeroRect];
	self.actionButton.bezelStyle = NSBezelStyleRounded;
	self.actionButton.target = self;
	self.actionButton.action = @selector(startStop:);
	self.actionButton.font = [NSFont systemFontOfSize:13];
	[self addSubview:self.actionButton];

	self.quitButton = [[NSButton alloc] initWithFrame:NSZeroRect];
	self.quitButton.bezelStyle = NSBezelStyleRounded;
	self.quitButton.title = @"Quit Menu";
	self.quitButton.target = self;
	self.quitButton.action = @selector(quit:);
	self.quitButton.font = [NSFont systemFontOfSize:13];
	[self addSubview:self.quitButton];
	return self;
}

- (void)applyJSONString:(NSString *)json {
	NSData *data = [json dataUsingEncoding:NSUTF8StringEncoding];
	id obj = [NSJSONSerialization JSONObjectWithData:data options:0 error:nil];
	if (![obj isKindOfClass:[NSDictionary class]]) {
		return;
	}
	self.model = obj;
	CGFloat h = panelHeight(self.model);
	self.frame = NSMakeRect(0, 0, kWidth, h);
	NSString *state = self.model[@"state"];
	BOOL stop = [state isEqualToString:@"running"] || [state isEqualToString:@"starting"];
	self.actionButton.title = stop ? @"Stop Engine" : @"Start Engine";
	CGFloat bw = 124;
	CGFloat qw = 108;
	CGFloat by = h - kPad - kButton;
	self.actionButton.frame = NSMakeRect(kPad, by, bw, kButton);
	self.quitButton.frame = NSMakeRect(kWidth - kPad - qw, by, qw, kButton);
	[self setNeedsDisplay:YES];
}

- (void)startStop:(id)sender {
	NSString *state = self.model[@"state"];
	if ([state isEqualToString:@"running"] || [state isEqualToString:@"starting"]) {
		ashoreOnStop();
	} else {
		ashoreOnStart();
	}
}

- (void)quit:(id)sender { ashoreOnQuit(); }

- (void)viewDidChangeEffectiveAppearance { [self setNeedsDisplay:YES]; }

- (void)drawRect:(NSRect)dirty {
	[[NSColor windowBackgroundColor] setFill];
	NSRectFill(self.bounds);
	NSString *state = self.model[@"state"] ?: @"stopped";
	NSString *title = @"Stopped";
	if ([state isEqualToString:@"running"]) {
		title = @"Running";
	} else if ([state isEqualToString:@"starting"]) {
		title = @"Starting";
	}
	drawText(title, NSMakeRect(kPad, kPad, kWidth - 2 * kPad, kTitle),
		 [NSFont systemFontOfSize:18 weight:NSFontWeightSemibold], NSColor.labelColor,
		 NSTextAlignmentLeft);
	if (![state isEqualToString:@"running"]) {
		return;
	}
	[self drawAggregateAtY:kPad + kTitle + kAfterTitle];
	[self drawRowsAtY:kPad + kTitle + kAfterTitle + kAgg + 8];
}

- (BOOL)dark { return isDark(self.effectiveAppearance); }

- (void)drawAggregateAtY:(CGFloat)y {
	NSDictionary *total = self.model[@"total"];
	if (![total isKindOfClass:[NSDictionary class]]) {
		return;
	}
	BOOL dark = [self dark];
	NSFont *value = [NSFont monospacedDigitSystemFontOfSize:13 weight:NSFontWeightSemibold];
	NSFont *label = [NSFont systemFontOfSize:11];
	NSArray *specs = @[
		@{@"a": total[@"cpu"] ?: @"—", @"b": @"", @"label": @"CPU", @"h1": total[@"cpuH"] ?: @[], @"c1": cpuColor(dark)},
		@{@"a": total[@"mem"] ?: @"—", @"b": @"", @"label": @"Memory", @"h1": total[@"memH"] ?: @[], @"c1": memColor(dark)},
		@{
			@"a": arrow(@"↓ ", total[@"rx"]),
			@"b": arrow(@"↑ ", total[@"tx"]),
			@"label": @"Network",
			@"h1": total[@"rxH"] ?: @[],
			@"h2": total[@"txH"] ?: @[],
			@"c1": rxColor(dark),
			@"c2": txColor(dark)
		},
	];
	CGFloat chartY = y + kValue * 2 + kLabel + 4;
	for (NSUInteger i = 0; i < specs.count; i++) {
		NSDictionary *spec = specs[i];
		CGFloat x = colX((int)i);
		drawText(spec[@"a"], NSMakeRect(x, y, kCol, kValue), value, NSColor.labelColor, NSTextAlignmentLeft);
		drawText(spec[@"b"], NSMakeRect(x, y + kValue, kCol, kValue), value, NSColor.labelColor, NSTextAlignmentLeft);
		drawText(spec[@"label"], NSMakeRect(x, y + kValue * 2, kCol, kLabel), label, NSColor.secondaryLabelColor, NSTextAlignmentLeft);
		NSRect chart = NSMakeRect(x, chartY, kCol, kChart);
		NSArray *h1 = spec[@"h1"];
		NSArray *h2 = spec[@"h2"];
		double maxv = arrayMax(h1);
		double max2 = arrayMax(h2);
		if (max2 > maxv) {
			maxv = max2;
		}
		maxv = chartMax(maxv);
		[[NSColor separatorColor] setStroke];
		NSBezierPath *base = [NSBezierPath bezierPath];
		base.lineWidth = 1;
		[base moveToPoint:NSMakePoint(NSMinX(chart), NSMaxY(chart) - 0.5)];
		[base lineToPoint:NSMakePoint(NSMaxX(chart), NSMaxY(chart) - 0.5)];
		[base stroke];
		strokeSeries(h1, chart, spec[@"c1"], maxv, NO);
		if (h2 != nil) {
			strokeSeries(h2, chart, spec[@"c2"], maxv, NO);
		}
	}
	CGFloat axisY = chartY + kChart + 2;
	drawText(@"5m", NSMakeRect(kPad, axisY, 40, kAxis), label, NSColor.tertiaryLabelColor, NSTextAlignmentLeft);
	drawText(@"now", NSMakeRect(kWidth - kPad - 40, axisY, 40, kAxis), label, NSColor.tertiaryLabelColor, NSTextAlignmentRight);
}

- (void)drawRowsAtY:(CGFloat)y {
	NSArray *rows = self.model[@"rows"];
	if (![rows isKindOfClass:[NSArray class]] || rows.count == 0) {
		drawText(@"No containers", NSMakeRect(kPad, y, kWidth - 2 * kPad, 20),
			 [NSFont systemFontOfSize:13], NSColor.secondaryLabelColor, NSTextAlignmentLeft);
		return;
	}
	BOOL dark = [self dark];
	NSFont *name = [NSFont systemFontOfSize:13 weight:NSFontWeightMedium];
	NSFont *value = [NSFont monospacedDigitSystemFontOfSize:12 weight:NSFontWeightRegular];
	for (NSUInteger i = 0; i < rows.count; i++) {
		NSDictionary *row = rows[i];
		if (![row isKindOfClass:[NSDictionary class]]) {
			continue;
		}
		CGFloat top = y + i * kRow;
		drawText(row[@"name"] ?: @"", NSMakeRect(kPad, top, kWidth - 2 * kPad, kRowName), name, NSColor.labelColor, NSTextAlignmentLeft);
		NSArray *vals = @[ row[@"cpu"] ?: @"—", row[@"mem"] ?: @"—", arrow(@"↓ ", row[@"rx"]) ];
		NSArray *hists = @[ row[@"cpuH"] ?: @[], row[@"memH"] ?: @[], row[@"rxH"] ?: @[] ];
		NSArray *colors = @[ cpuColor(dark), memColor(dark), rxColor(dark) ];
		CGFloat vy = top + kRowName;
		CGFloat cy = vy + kRowValues + 4;
		for (NSUInteger c = 0; c < 3; c++) {
			CGFloat x = colX((int)c);
			NSString *second = @"";
			NSArray *h2 = nil;
			NSColor *c2 = nil;
			if (c == 2) {
				second = arrow(@"↑ ", row[@"tx"]);
				h2 = row[@"txH"];
				c2 = txColor(dark);
			}
			drawText(vals[c], NSMakeRect(x, vy, kCol, kValue), value, NSColor.labelColor, NSTextAlignmentLeft);
			drawText(second, NSMakeRect(x, vy + kValue, kCol, kValue), value, NSColor.labelColor, NSTextAlignmentLeft);
			NSRect chart = NSMakeRect(x, cy, kCol, kRowChart);
			NSArray *h1 = hists[c];
			double maxv = arrayMax(h1);
			double max2 = arrayMax(h2);
			if (max2 > maxv) {
				maxv = max2;
			}
			maxv = chartMax(maxv);
			strokeSeries(h1, chart, colors[c], maxv, NO);
			if (h2 != nil) {
				strokeSeries(h2, chart, c2, maxv, NO);
			}
		}
	}
	NSInteger more = [self.model[@"more"] integerValue];
	if (more > 0) {
		CGFloat my = y + rows.count * kRow;
		drawText([NSString stringWithFormat:@"+ %ld more", (long)more],
			 NSMakeRect(kPad, my, kWidth - 2 * kPad, 16),
			 [NSFont systemFontOfSize:12], NSColor.secondaryLabelColor, NSTextAlignmentLeft);
	}
}

- (NSImage *)barImage {
	CGFloat group = 14 + 3 + 64;
	CGFloat width = 3 * group + 2 * 10;
	CGFloat height = 18;
	NSDictionary *total = self.model[@"total"];
	NSString *state = self.model[@"state"];
	BOOL live = [state isEqualToString:@"running"];
	NSImage *image = [NSImage imageWithSize:NSMakeSize(width, height) flipped:NO drawingHandler:^BOOL(NSRect dst) {
		NSArray *hists = @[ total[@"cpuH"] ?: @[], total[@"memH"] ?: @[], total[@"rxH"] ?: @[] ];
		NSArray *letters = @[ @"C", @"M", @"N" ];
		NSFont *font = [NSFont systemFontOfSize:9 weight:NSFontWeightSemibold];
		NSColor *ink = [NSColor colorWithWhite:0 alpha:live ? 1 : 0.35];
		for (NSUInteger i = 0; i < 3; i++) {
			CGFloat x = i * (group + 10);
			drawText(letters[i], NSMakeRect(x, 3, 14, 12), font, ink, NSTextAlignmentLeft);
			if (!live) {
				continue;
			}
			NSRect chart = NSMakeRect(x + 16, 2, 64, 14);
			double maxv = arrayMax(hists[i]);
			if (i == 2) {
				double tx = arrayMax(total[@"txH"]);
				if (tx > maxv) {
					maxv = tx;
				}
			}
			maxv = chartMax(maxv);
			strokeSeries(hists[i], chart, ink, maxv, YES);
			if (i == 2) {
				strokeSeries(total[@"txH"], chart, [NSColor colorWithWhite:0 alpha:0.45], maxv, YES);
			}
		}
		return YES;
	}];
	image.template = YES;
	return image;
}

@end

static AshorePanel *gPanel;
static NSStatusItem *gItem;
static NSPopover *gPopover;

static void ensureApp(void) {
	[NSApplication sharedApplication];
	[NSApp setActivationPolicy:NSApplicationActivationPolicyAccessory];
}

static void applyOnMain(NSString *json) {
	if (gPanel == nil) {
		gPanel = [[AshorePanel alloc] initWithFrame:NSMakeRect(0, 0, kWidth, 80)];
	}
	[gPanel applyJSONString:json];
	if (gPopover != nil) {
		gPopover.contentSize = gPanel.frame.size;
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
	if (gPopover.shown) {
		[gPopover close];
		gItem.button.highlighted = NO;
		return;
	}
	gItem.button.highlighted = YES;
	NSRect bounds = gItem.button.bounds;
	[gPopover showRelativeToRect:bounds ofView:gItem.button preferredEdge:NSRectEdgeMinY];
}
@end

static AshoreToggle *gToggle;

void AshoreMenuInit(void) {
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

	gPopover = [[NSPopover alloc] init];
	gPopover.behavior = NSPopoverBehaviorTransient;
	gPopover.animates = YES;
	NSViewController *vc = [[NSViewController alloc] init];
	vc.view = gPanel;
	gPopover.contentViewController = vc;
	gPopover.contentSize = gPanel.frame.size;
	[[NSNotificationCenter defaultCenter] addObserverForName:NSPopoverDidCloseNotification
							  object:gPopover
							   queue:nil
						      usingBlock:^(NSNotification *note) {
							gItem.button.highlighted = NO;
						      }];
}

void AshoreMenuRun(void) { [NSApp run]; }

void AshoreMenuStop(void) {
	dispatch_async(dispatch_get_main_queue(), ^{
		[NSApp terminate:nil];
	});
}

void AshoreMenuApply(const char *json) {
	if (json == nil) {
		return;
	}
	NSString *s = [NSString stringWithUTF8String:json];
	if (s == nil) {
		return;
	}
	dispatch_async(dispatch_get_main_queue(), ^{
		applyOnMain(s);
	});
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
	@autoreleasepool {
		ensureApp();
		AshorePanel *panel = [[AshorePanel alloc] initWithFrame:NSMakeRect(0, 0, kWidth, 80)];
		panel.appearance = [NSAppearance appearanceNamed:dark ? NSAppearanceNameDarkAqua : NSAppearanceNameAqua];
		[panel applyJSONString:[NSString stringWithUTF8String:json]];
		return writePNG(panel, [NSString stringWithUTF8String:path]);
	}
}

int AshoreMenuRenderBarPNG(const char *json, const char *path) {
	@autoreleasepool {
		ensureApp();
		AshorePanel *panel = [[AshorePanel alloc] initWithFrame:NSZeroRect];
		[panel applyJSONString:[NSString stringWithUTF8String:json]];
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
		rep.size = rect.size;
		[NSGraphicsContext saveGraphicsState];
		[NSGraphicsContext setCurrentContext:[NSGraphicsContext graphicsContextWithBitmapImageRep:rep]];
		[[NSColor whiteColor] setFill];
		NSRectFill(rect);
		[image drawInRect:rect];
		[NSGraphicsContext restoreGraphicsState];
		NSData *png = [rep representationUsingType:NSBitmapImageFileTypePNG properties:@{}];
		return [png writeToFile:[NSString stringWithUTF8String:path] atomically:YES] ? 1 : 0;
	}
}
