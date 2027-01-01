package render

import (
	"math"
	"strconv"
	"strings"
)

const (
	tileSize  = 256
	mapWidth  = 768
	mapMargin = 48 // Free space around the outermost pins.
	maxZoom   = 15
)

var mapHeights = map[string]float64{"small": 300, "medium": 432, "large": 560, "extra_large": 700}

// point is a position on a map of the world with a width of 1.
type point struct {
	x, y float64
	name string
}

// places draws the map view: tiles with numbered pins, and the places as a list.
func (v *view) places() string {
	name := v.find(v.config.Get("map_by").String())
	if name == "" {
		name = v.first("place")
	}
	var points []point
	items := ""
	for _, record := range v.records {
		property := record.Get("properties", name)
		place := property.Get("place")
		items += `<li>`
		if place.Get("lat").IsSet() && place.Get("lon").IsSet() {
			latitude := max(-85, min(85, place.Get("lat").Float())) * math.Pi / 180
			points = append(points, point{
				x:    (place.Get("lon").Float() + 180) / 360,
				y:    0.5 - math.Log(math.Tan(math.Pi/4+latitude/2))/(2*math.Pi),
				name: place.Get("name").Or(place.Get("address").String()),
			})
			items += `<span class="notion-map-number">` + strconv.Itoa(len(points)) + `</span>`
		}
		items += `<div>` + v.card(record, name)
		if address := v.propertyHTML(property, v.schema(name), v.schema("")); address != "" {
			items += `<div class="notion-map-address">` + address + `</div>`
		}
		items += `</div></li>`
	}
	height, isKnown := mapHeights[v.config.Get("height").String()]
	if !isKnown {
		height = mapHeights["medium"]
	}
	return v.mapHTML(points, height) + `<ol class="notion-map-list">` + items + `</ol>`
}

func (v *view) mapHTML(points []point, height float64) string {
	if len(points) == 0 || v.options.Tiles == "" {
		return ""
	}
	west, east, north, south := points[0].x, points[0].x, points[0].y, points[0].y
	for _, point := range points {
		west, east = min(west, point.x), max(east, point.x)
		north, south = min(north, point.y), max(south, point.y)
	}
	zoom := maxZoom
	size := func() float64 { return tileSize * math.Pow(2, float64(zoom)) }
	for zoom > 1 && ((east-west)*size() > mapWidth-2*mapMargin || (south-north)*size() > height-2*mapMargin) {
		zoom--
	}
	count := 1 << zoom
	left := (east+west)/2*size() - mapWidth/2
	top := (south+north)/2*size() - height/2
	place := func(x, y float64) string {
		return "left: " + rounded(100*x/mapWidth, 3) + "%; top: " + rounded(100*y/height, 3) + "%"
	}

	html := `<div class="notion-map" style="aspect-ratio: ` + strconv.Itoa(mapWidth) + ` / ` + strconv.Itoa(int(height)) + `">`
	for row := int(math.Floor(top / tileSize)); float64(row*tileSize) < top+height; row++ {
		for column := int(math.Floor(left / tileSize)); float64(column*tileSize) < left+mapWidth; column++ {
			if row < 0 || row >= count {
				continue
			}
			address := strings.NewReplacer("{z}", strconv.Itoa(zoom), "{x}", strconv.Itoa((column%count+count)%count), "{y}", strconv.Itoa(row)).Replace(v.options.Tiles)
			html += `<img class="notion-map-tile" src="` + escapeURL(address) + `" alt="" loading="lazy" style="` + place(float64(column*tileSize)-left, float64(row*tileSize)-top) + `; width: ` + rounded(100*float64(tileSize)/mapWidth, 3) + `%">`
		}
	}
	for index, point := range points {
		html += `<span class="notion-map-pin" style="` + place(point.x*size()-left, point.y*size()-top) + `" title="` + escape(point.name) + `">` + strconv.Itoa(index+1) + `</span>`
	}
	return html + `<a class="notion-map-credit" href="https://www.openstreetmap.org/copyright" target="_blank" rel="noopener noreferrer">© OpenStreetMap</a></div>`
}
