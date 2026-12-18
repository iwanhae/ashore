#import "panel_internal.h"

BOOL isDark(NSAppearance *appearance) {
	NSAppearanceName name = [appearance bestMatchFromAppearancesWithNames:@[
		NSAppearanceNameAqua, NSAppearanceNameDarkAqua
	]];
	return [name isEqualToString:NSAppearanceNameDarkAqua];
}

// Series colors follow the system palette so strokes stay vibrant and legible
// on the translucent material and adapt to dark mode and contrast settings.
NSColor *cpuColor(void) { return NSColor.systemBlueColor; }
NSColor *memColor(void) { return NSColor.systemGreenColor; }
NSColor *rxColor(void) { return NSColor.systemTealColor; }
NSColor *txColor(void) { return NSColor.systemOrangeColor; }

double chartMax(double m) {
	if (m < 1e-9) {
		return 1;
	}
	return m * 1.2;
}

double arrayMax(NSArray *hist) {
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
void drawSeries(NSArray *hist, NSRect rect, NSColor *color, double maxv, BOOL yUp, CGFloat fillAlpha, CGFloat lineWidth) {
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

void drawText(NSString *s, NSRect rect, NSFont *font, NSColor *color, NSTextAlignment align) {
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

NSString *arrow(NSString *prefix, NSString *value) {
	if (value == nil || [value isEqualToString:@"—"] || value.length == 0) {
		return @"—";
	}
	return [prefix stringByAppendingString:value];
}

CGFloat colX(int i) { return kPad + i * (kCol + kGap); }

// Forwarded host ports render as ":9001 :8025"; beyond three, "+N" marks the rest.
NSString *portBadge(NSArray *ports) {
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
void drawAshoreMark(NSRect rect, BOOL live, BOOL alert) {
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

	if (alert) {
		[[NSColor colorWithWhite:0 alpha:1] setFill];
		[[NSBezierPath bezierPathWithOvalInRect:NSMakeRect(x + 7.2, y + 13.2, 3.6, 3.6)] fill];
	}
}

// The track carries a wash of its series color so each column reads as its
// metric even before the sparkline lands on it.
void drawTrack(NSRect rect, NSColor *color, CGFloat alpha) {
	[[color colorWithAlphaComponent:alpha] setFill];
	[[NSBezierPath bezierPathWithRoundedRect:rect xRadius:4 yRadius:4] fill];
}

NSString *modelError(NSDictionary *model) {
	if (![model isKindOfClass:[NSDictionary class]]) {
		return nil;
	}
	id v = model[@"error"];
	if (![v isKindOfClass:[NSString class]]) {
		return nil;
	}
	NSString *s = [(NSString *)v stringByTrimmingCharactersInSet:[NSCharacterSet whitespaceAndNewlineCharacterSet]];
	return s.length > 0 ? s : nil;
}

CGFloat errorMessageHeight(NSString *msg) {
	if (msg.length == 0) {
		return 0;
	}
	CGFloat textWidth = kWidth - 2 * kPad - 2 * kErrorPadX;
	NSFont *font = [NSFont systemFontOfSize:11.5 weight:NSFontWeightMedium];
	NSRect bounds = [msg boundingRectWithSize:NSMakeSize(textWidth, kErrorLineHeight * 2)
					  options:NSStringDrawingUsesLineFragmentOrigin | NSStringDrawingTruncatesLastVisibleLine
				       attributes:@{NSFontAttributeName: font}
					  context:nil];
	CGFloat h = ceil(NSHeight(bounds));
	if (h < kErrorLineHeight) {
		h = kErrorLineHeight;
	}
	if (h > kErrorLineHeight * 2) {
		h = kErrorLineHeight * 2;
	}
	return h;
}

CGFloat errorBannerHeight(NSDictionary *model) {
	NSString *msg = modelError(model);
	if (msg == nil) {
		return 0;
	}
	return kErrorPadY + errorMessageHeight(msg) + kErrorHintGap + kErrorHintHeight + kErrorPadY;
}

CGFloat errorSectionHeight(NSDictionary *model) {
	CGFloat h = errorBannerHeight(model);
	return h > 0 ? kErrorGap + h : 0;
}

NSRect errorBannerRect(NSDictionary *model) {
	CGFloat h = errorBannerHeight(model);
	if (h <= 0) {
		return NSZeroRect;
	}
	return NSMakeRect(kPad, kPad + kHeader + kErrorGap, kWidth - 2 * kPad, h);
}

// rowsContentHeight is the drawn height of every row, or the empty-state line.
CGFloat rowsContentHeight(NSDictionary *model) {
	NSArray *rows = model[@"rows"];
	NSUInteger n = [rows isKindOfClass:[NSArray class]] ? rows.count : 0;
	return n == 0 ? 20 : n * kRow;
}

// The rows viewport is the scrollable area below the aggregate charts.
CGFloat rowsAreaHeight(NSDictionary *model) {
	if (![model[@"state"] isEqualToString:@"running"]) {
		return 0;
	}
	return MIN(rowsContentHeight(model), kRowsMax);
}

CGFloat podsContentHeight(NSDictionary *k8sModel, BOOL showSystem) {
	CGFloat h = 0;

	NSArray *services = k8sModel[@"services"];
	NSUInteger visibleServices = 0;
	if ([services isKindOfClass:[NSArray class]]) {
		for (id item in services) {
			if (![item isKindOfClass:[NSDictionary class]]) {
				continue;
			}
			id sys = item[@"system"];
			if ([sys isKindOfClass:[NSNumber class]] && [sys boolValue]) {
				continue;
			}
			visibleServices++;
		}
	}
	if (visibleServices > 0) {
		h += kServiceHeaderRow + visibleServices * kServiceRow + kServiceSectionGap;
	}

	NSArray *pods = k8sModel[@"pods"];
	if (![pods isKindOfClass:[NSArray class]] || pods.count == 0) {
		return h > 0 ? h + kServiceHeaderRow + 24 : 24;
	}
	if (visibleServices > 0) {
		h += kServiceHeaderRow;
	}
	NSUInteger userCount = 0;
	NSUInteger sysCount = 0;
	for (id item in pods) {
		if (![item isKindOfClass:[NSDictionary class]]) {
			continue;
		}
		id sys = item[@"system"];
		if ([sys isKindOfClass:[NSNumber class]] && [sys boolValue]) {
			sysCount++;
		} else {
			userCount++;
		}
	}
	if (userCount > 0) {
		h += userCount * kPodRow;
	} else if (sysCount > 0) {
		h += kEmptyWorkloadsRow;
	}
	if (sysCount > 0) {
		h += kSystemToggleRow;
		if (showSystem) {
			h += sysCount * kPodRow;
		}
	}
	return h > 0 ? h : 24;
}

CGFloat podsAreaHeight(NSDictionary *k8sModel, BOOL showSystem) {
	if (![k8sModel[@"state"] isEqualToString:@"running"]) {
		return 0;
	}
	return MIN(podsContentHeight(k8sModel, showSystem), kRowsMax);
}

CGFloat panelHeightForTab(NSDictionary *dockerModel, NSDictionary *k8sModel, AshoreTab tab, BOOL showSystem) {
	NSDictionary *active = (tab == AshoreTabK8s) ? k8sModel : dockerModel;
	CGFloat h = kPad + kHeader + errorSectionHeight(active) + kPad;
	NSString *state = active[@"state"] ?: @"stopped";
	if ([state isEqualToString:@"running"]) {
		CGFloat listH = (tab == AshoreTabK8s)
			? podsAreaHeight(k8sModel, showSystem)
			: rowsAreaHeight(dockerModel);
		h += kAfterHeader + kAgg + 8 + listH;
	} else {
		h += kAfterHeader + kEmptyState;
	}
	return h;
}

CGFloat panelHeight(NSDictionary *model) {
	return panelHeightForTab(model, nil, AshoreTabDocker, NO);
}
