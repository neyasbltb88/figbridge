package compare

// Every threshold and weight of the comparison lives here. Pixel values are in pixels of the
// reference at 1× (1 CSS px = 1 px, as benchmark/sources draws them; a Retina reference is scaled down first).

const (
	// Weights of the four parts in Similarity (plan score-layout-1: 25 each before calibration).
	WeightB1 = 25.0
	WeightB2 = 25.0
	WeightB3 = 25.0
	WeightB4 = 25.0

	// B1: sections carry this share of presence, elements (text lines, shapes) the rest.
	presenceSections = 0.3
	// An extra section or element weighs this much of a missing one: drawing more than the
	// reference shows is a smaller fault than leaving something out.
	extraWeight = 0.5

	// B2 shares: root size, section bounds, element positions.
	geometryRoot     = 0.25
	geometrySections = 0.25
	geometryElements = 0.5
	// RUBRIC.md B2: the whole size within ±2 %, an element within ±8 px.
	rootTolerance = 0.02
	// Root size error at which its credit reaches zero (0.02 + 0.15: a 1440 frame for a 1280 picture).
	rootZero     = 0.15
	posTolerance = 8.0
	// Error past the tolerance at which an element's position credit reaches zero.
	posZero = 56.0
	// Element positions: half the credit for the position within its section, half for the
	// spacing to the element above — one wrong gap is then one fault, not a fault of everything below.
	posAbsolute = 0.5
	// A font substitute (Arimo for Arial, Inter for Arial) changes the width of a line: width costs
	// an element at most this share of its position credit.
	widthCap = 0.08

	// B3 shares: section backgrounds, element heights (≈ font size), baseline pitch, ink colour.
	styleBackground = 0.25
	styleSize       = 0.3
	stylePitch      = 0.2
	styleColor      = 0.25
	// ΔE (CIE76) below which two colours count as the same: 2.3 is "just noticeable", screenshots
	// of one colour through different renderers stay within ~5; antialiased small text ink within ~12.
	backgroundDeltaE = 6.0
	inkDeltaE        = 14.0
	colorZero        = 40.0
	// Height of a line: a font size apart is ~7 % at 15 px; Inter vs Arial at one size differ by ~3 %.
	sizeTolerance = 0.1
	sizeZero      = 0.4
	// Baseline pitch (line height): ±2 px or ±8 %, the larger.
	pitchTolerancePx = 2.0
	pitchTolerance   = 0.08

	// B4: SSIM over 16 px windows with an 8 px step, on luminance averaged over ssimScale×ssimScale
	// pixels (a 16 px window is 8×8 samples): glyphs of a substitute font blur into the same strokes.
	// A window where both sides are flat (σ < flatSigma) weighs flatWeight: empty background agrees
	// trivially and would hide the content.
	ssimWindow = 16
	ssimStep   = 8
	ssimScale  = 2
	flatSigma  = 4.0
	flatWeight = 0.2
	// SSIM of renders that look the same (another font engine, antialiasing) stays above ssimFull;
	// at ssimNone and below nothing is alike. Mapped linearly between.
	ssimFull = 0.9
	ssimNone = 0.2
	// Photo and other mixed sections: lines are not searched there and their SSIM weighs this much.
	mixedWeight = 0.5
	// A visual finding: a 64 px cell whose content windows average below visualBad.
	visualCell = 64
	visualBad  = 0.35

	// Sections are stripes of one background at least this tall. A row's background is the colour of
	// its last (else first) edgeWidth pixels when they agree (cards covering most of a row do not make
	// it a section of their own).
	sectionMinHeight = 6
	edgeWidth        = 4
	// A stripe whose 8 commonest colours cover less than photoPalette of it is a photo (mixed), even
	// with a flat edge; sections of UI stay above 0.8 (background, cards, text and antialiasing).
	photoPalette = 0.6
	// Two sections pair up when their pair score reaches sectionMatch (background 0.4, height
	// ratio 0.3, vertical overlap 0.3).
	sectionMatch = 0.45
	// Section bounds within ±posTolerance; worse than sectionBad px is a finding.
	sectionBad = 24.0

	// Elements: ink is a pixel farther than inkDistance (RGB) from the section's background, as
	// in inspect_image. Ink runs closer than joinGap px join (letters and words into a line).
	inkDistance = 60.0
	joinGap     = 8
	// Shorter than minElement px (rules, borders) or smaller than minArea px² (a check mark, a dot
	// of a star) is not an element.
	minElement = 3
	minArea    = 30
	// Missing or extra elements closer than clusterGap px make one finding (a missing header is
	// one fault, not ten).
	clusterGap = 24
	// A filled shape (button, badge, checkbox): ink covers ≥ solidDensity of its box and both sides ≥ solidSide.
	solidDensity = 0.55
	solidSide    = 12
	// Taller than maxText px and not filled: an icon or an illustration, not a line of text.
	maxText = 72
	// Element matching: the strict window around the expected position, then a loose one for
	// elements that agree closely in size and colour (a whole block moved down).
	matchDX     = 48
	matchDY     = 32
	looseDY     = 400
	looseDX     = 8
	looseWidth  = 0.25
	maxElements = 4000
	kindPenalty = 20.0
)
