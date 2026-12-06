// Package web embeds the bootstrap page served on 127.0.0.1.
//
// This page is cockpit-lite: a plain, framework-free view that proves the seam
// (ct127/v1 in, pixels out). It is not the product skin — the confirmed default
// skin is the mini-3d-office diorama, which lands as a skin pack and a builtin
// renderer without touching internal/ or cmd/ (IMPLEMENTATION_PLAN §9).
package web

import "embed"

// FS holds the page and its assets.
//
//go:embed index.html
var FS embed.FS
