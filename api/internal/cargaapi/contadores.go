package cargaapi

import _ "embed"

// ContadoresSQL acerta os contadores de numeração depois de semear uma empresa por SQL («{{T}}» é o id dela). Usado por
// `carga semear` e pela massa dos testes de desempenho.
//
//go:embed contadores.sql
var ContadoresSQL string
