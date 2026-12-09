package jsonlab

import "math"

// File ini berisi tipe pendukung untuk latihan. Kamu TIDAK perlu mengubahnya.

// Shape adalah bentuk geometri yang bisa dihitung luasnya (Soal 3).
type Shape interface {
	Area() float64
}

// Circle adalah lingkaran. JSON: {"r": 2}
type Circle struct {
	R float64 `json:"r"`
}

// Area mengembalikan luas lingkaran.
func (c Circle) Area() float64 { return math.Pi * c.R * c.R }

// Rect adalah persegi panjang. JSON: {"w": 3, "h": 4}
type Rect struct {
	W float64 `json:"w"`
	H float64 `json:"h"`
}

// Area mengembalikan luas persegi panjang.
func (r Rect) Area() float64 { return r.W * r.H }

// Item adalah satu elemen array JSON di Soal 5. JSON: {"id": 1, "name": "a"}
type Item struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}
