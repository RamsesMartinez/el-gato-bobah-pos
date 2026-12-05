package mailtpl

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
)

// logoHeight es el alto del logo en la cabecera; maxLogoWidth topa uno muy apaisado.
const (
	logoHeight   = 48
	maxLogoWidth = 200
	// maxLogoSide es el mismo tope que domain.MaxLogoSide (mailtpl no depende de domain).
	maxLogoSide = 1024
)

// Logo es el logo de la empresa ya preparado para el correo: PNG sobre blanco y con su tamaño.
type Logo struct {
	data          []byte
	Width, Height int
}

// NewLogo prepara el logo del ticket para el correo, o devuelve nil si no se puede usar (sin logo,
// WebP —Outlook de escritorio no lo pinta— o un archivo que no decodifica).
//
// Se aplana sobre blanco: un PNG transparente con trazo oscuro desaparece en el modo oscuro de Gmail,
// que no lee el CSS que le pondría fondo. Y lleva ancho y alto calculados: Outlook de escritorio usa
// los atributos e ignora `width:auto`, y deforma un logo apaisado.
func NewLogo(data []byte, mime string) *Logo {
	// Las dimensiones se leen ANTES de decodificar: un encabezado que declare 60000×60000 haría que
	// Decode reservara gigabytes. La subida ya topa a domain.MaxLogoSide, pero un logo pudo entrar a la
	// columna por otra vía (un SQL de datos, un respaldo viejo), y esto corre desde /forgot sin sesión.
	if mime == "image/png" || mime == "image/jpeg" {
		cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
		if err != nil || cfg.Width > maxLogoSide || cfg.Height > maxLogoSide {
			return nil
		}
	}
	var img image.Image
	var err error
	switch mime {
	case "image/png":
		img, err = png.Decode(bytes.NewReader(data))
	case "image/jpeg":
		img, err = jpeg.Decode(bytes.NewReader(data))
	default:
		return nil
	}
	if err != nil {
		return nil
	}
	b := img.Bounds()
	if b.Dx() == 0 || b.Dy() == 0 {
		return nil
	}
	flat := image.NewRGBA(b)
	draw.Draw(flat, b, &image.Uniform{C: color.White}, image.Point{}, draw.Src)
	draw.Draw(flat, b, img, b.Min, draw.Over)
	var out bytes.Buffer
	if err := png.Encode(&out, flat); err != nil {
		return nil
	}
	w, h := b.Dx()*logoHeight/b.Dy(), logoHeight
	if w > maxLogoWidth {
		w, h = maxLogoWidth, b.Dy()*maxLogoWidth/b.Dx()
	}
	return &Logo{data: out.Bytes(), Width: max(w, 1), Height: max(h, 1)}
}
