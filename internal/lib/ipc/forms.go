package ipc

import "image"

type Option struct {
	Selected bool   `json:"selected,omitempty"`
	Label    string `json:"label"`
	Value    string `json:"value"`
	Disabled bool   `json:"disabled"`
}

type ControlStyle struct {
	Native bool    `json:"native,omitempty"` // keep the platform bezel and colors
	Size   float64 `json:"size"`
	Inset  int     `json:"inset"`
	Top    int     `json:"top,omitempty"` // the space above a textarea’s first line
	End    int     `json:"end,omitempty"` // the space after a menu's label
	RGB    uint32  `json:"rgb"`
}

type Control struct {
	SearchArea        bool            `json:"searchArea,omitempty"`
	Inert             bool            `json:"inert,omitempty"` // it ignores the mouse
	PageButton        bool            `json:"pageButton,omitempty"`
	TextStyle         *ControlStyle   `json:"textStyle,omitempty"`
	SelectStyle       *ControlStyle   `json:"selectStyle,omitempty"`
	Multiple          bool            `json:"multiple,omitempty"`
	PlaceholderOption bool            `json:"placeholderOption,omitempty"`
	Override          *Form           `json:"override,omitempty"`
	Pattern           *string         `json:"pattern,omitempty"`
	Min               string          `json:"min,omitempty"`
	Max               string          `json:"max,omitempty"`
	Step              string          `json:"step,omitempty"`
	MinLength         *int            `json:"minLength,omitempty"`
	MaxLength         *int            `json:"maxLength,omitempty"`
	Accept            string          `json:"accept,omitempty"`
	ID                int             `json:"id"`
	Form              int             `json:"form"`
	Kind              string          `json:"kind"`
	Name              string          `json:"name"`
	Label             string          `json:"label"`
	Value             string          `json:"value"`
	Placeholder       string          `json:"placeholder"`
	Required          bool            `json:"required"`
	Disabled          bool            `json:"disabled"`
	ReadOnly          bool            `json:"readOnly"`
	Checked           bool            `json:"checked"`
	Selected          int             `json:"selected"`
	Options           []Option        `json:"options"`
	Bounds            image.Rectangle `json:"bounds"`
}

type Form struct {
	Encoding   string `json:"encoding,omitempty"`
	NoValidate bool   `json:"noValidate,omitempty"`
	Blocked    bool   `json:"blocked,omitempty"`
	Action     string `json:"action"`
	Method     string `json:"method"`
}

type Field struct {
	Name, Value string
	File        *Upload
}
type Upload struct {
	Size int64
	Type string
}
