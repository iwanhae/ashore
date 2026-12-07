#import "panel_internal.h"

@implementation AshoreRowsView

- (BOOL)isFlipped { return YES; }

- (BOOL)dark { return isDark(self.effectiveAppearance); }

- (void)viewDidChangeEffectiveAppearance {
	[self setNeedsDisplay:YES];
}

- (void)drawRect:(NSRect)dirty {
	(void)dirty;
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
