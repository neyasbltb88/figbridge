package psdconv

// PsdDoc is the normalized JSON structure produced by the JS PSD reader (plugin/src/psd-reader/types.ts).
type PsdDoc struct {
	Width        int        `json:"width"`
	Height       int        `json:"height"`
	DPI          float64    `json:"dpi"`
	Mode         string     `json:"mode"`
	Depth        int        `json:"depth"`
	HasComposite bool       `json:"hasComposite"`
	ICCProfile   string     `json:"iccProfile"`
	GlobalAngle  float64    `json:"globalAngle"`
	Layers       []PsdLayer `json:"layers"`
}

// PsdLayer is one layer or group in top-to-bottom Photoshop panel order.
type PsdLayer struct {
	ID          int           `json:"id"`
	Name        string        `json:"name"`
	Kind        string        `json:"kind"` // group|text|shape|smartObject|adjustment|fill|pixel
	Visible     bool          `json:"visible"`
	Opacity     float64       `json:"opacity"`
	FillOpacity float64       `json:"fillOpacity"`
	BlendMode   string        `json:"blendMode"`
	Clipped     bool          `json:"clipped"`
	Bounds      Rect          `json:"bounds"`
	HasPixels   bool          `json:"hasPixels"`
	Mask        *PixelMask    `json:"mask,omitempty"`
	VectorMask  *VectorMask   `json:"vectorMask,omitempty"`
	Effects     []Effect      `json:"effects"`
	Text        *TextInfo     `json:"text,omitempty"`
	Shape       *ShapeInfo    `json:"shape,omitempty"`
	Fill        *Fill         `json:"fill,omitempty"`
	Adjustment  string        `json:"adjustment,omitempty"`
	Artboard    *ArtboardInfo `json:"artboard,omitempty"`
	Children    []PsdLayer    `json:"children,omitempty"`
}

// Rect is a pixel bounding box in document coordinates.
type Rect struct {
	Left   float64 `json:"left"`
	Top    float64 `json:"top"`
	Right  float64 `json:"right"`
	Bottom float64 `json:"bottom"`
}

func (r Rect) Width() float64  { return r.Right - r.Left }
func (r Rect) Height() float64 { return r.Bottom - r.Top }

// RGBA is [r, g, b, a] with 0..255 components.
type RGBA [4]uint8

// SvgPath is one path component from pathToSvg.
type SvgPath struct {
	Op int    `json:"op"` // 1 combine, 2 subtract, 3 intersect, 0 exclude
	D  string `json:"d"`
}

type VectorMask struct {
	Paths []SvgPath `json:"paths"`
}

type PixelMask struct {
	Bounds       Rect    `json:"bounds"`
	DefaultColor int     `json:"defaultColor"` // 0 or 255
	Density      float64 `json:"density"`
	Feather      float64 `json:"feather"`
}

type ArtboardInfo struct {
	Bounds     Rect  `json:"bounds"`
	Background *RGBA `json:"background,omitempty"`
}

type TextTransform struct {
	XX float64 `json:"xx"`
	XY float64 `json:"xy"`
	YX float64 `json:"yx"`
	YY float64 `json:"yy"`
	TX float64 `json:"tx"`
	TY float64 `json:"ty"`
}

type TextRun struct {
	Start         int         `json:"start"`
	End           int         `json:"end"`
	Font          string      `json:"font"`
	Size          float64     `json:"size"`
	Color         RGBA        `json:"color"`
	Leading       interface{} `json:"leading"` // float64 or "auto"
	Tracking      float64     `json:"tracking"`
	FauxBold      bool        `json:"fauxBold"`
	FauxItalic    bool        `json:"fauxItalic"`
	Underline     bool        `json:"underline"`
	Strikethrough bool        `json:"strikethrough"`
	Caps          string      `json:"caps"`
	Baseline      string      `json:"baseline"`
	BaselineShift float64     `json:"baselineShift"`
}

type TextParagraph struct {
	Start int    `json:"start"`
	End   int    `json:"end"`
	Align string `json:"align"`
}

type TextInfo struct {
	Text       string          `json:"text"`
	Transform  TextTransform   `json:"transform"`
	Frame      *Rect           `json:"frame,omitempty"`
	Box        *Rect           `json:"box,omitempty"`
	BBox       *Rect           `json:"bbox,omitempty"`
	Runs       []TextRun       `json:"runs"`
	Paragraphs []TextParagraph `json:"paragraphs"`
	Warped     bool            `json:"warped"`
	Vertical   bool            `json:"vertical"`
}

type Point struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

type LineInfo struct {
	Start  Point   `json:"start"`
	End    Point   `json:"end"`
	Weight float64 `json:"weight"`
}

type ShapePrimitive struct {
	Type   string     `json:"type"` // rectangle|roundedRectangle|ellipse|line
	Bounds Rect       `json:"bounds"`
	Radii  *[4]float64 `json:"radii,omitempty"`
	Line   *LineInfo  `json:"line,omitempty"`
}

type ShapeInfo struct {
	Primitives []ShapePrimitive `json:"primitives,omitempty"`
	Paths      []SvgPath        `json:"paths"`
	Fill       Fill             `json:"fill"`
	Stroke     *Stroke          `json:"stroke,omitempty"`
}

type GradientStop struct {
	Position float64 `json:"position"`
	Color    RGBA    `json:"color"`
}

type Gradient struct {
	Style   string         `json:"style"` // linear|radial|angle|reflected|diamond
	Angle   float64        `json:"angle"`
	Scale   float64        `json:"scale"`
	Reverse bool           `json:"reverse"`
	Stops   []GradientStop `json:"stops"`
}

type Fill struct {
	Type     string    `json:"type"` // solid|gradient|pattern|none
	Color    *RGBA     `json:"color,omitempty"`
	Gradient *Gradient `json:"gradient,omitempty"`
}

type Stroke struct {
	Width     float64   `json:"width"`
	Alignment string    `json:"alignment"` // inside|center|outside
	Fill      Fill      `json:"fill"`
	Dashes    []float64 `json:"dashes,omitempty"`
	Opacity   float64   `json:"opacity"`
}

type Effect struct {
	Type         string    `json:"type"`
	BlendMode    string    `json:"blendMode"`
	Opacity      float64   `json:"opacity"`
	Color        *RGBA     `json:"color,omitempty"`
	Gradient     *Gradient `json:"gradient,omitempty"`
	Angle        float64   `json:"angle,omitempty"`
	Distance     float64   `json:"distance,omitempty"`
	Size         float64   `json:"size,omitempty"`
	Spread       float64   `json:"spread,omitempty"`
	Choke        float64   `json:"choke,omitempty"`
	Position     string    `json:"position,omitempty"`
	Source       string    `json:"source,omitempty"`
	GlowGradient *Gradient `json:"glowGradient,omitempty"`
}
