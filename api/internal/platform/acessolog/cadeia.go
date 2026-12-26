package acessolog

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

// TamanhoHash é o tamanho do sha256.
const TamanhoHash = sha256.Size

// HashZero é o «hash anterior» da primeira linha de cada empresa.
func HashZero() []byte { return make([]byte, TamanhoHash) }

// Linha é uma linha da trilha como fica no banco. uuid.Nil e texto vazio valem NULL; Quantidade nil vale NULL.
type Linha struct {
	ID           uuid.UUID
	TenantID     uuid.UUID
	Seq          int64
	CriadoEm     time.Time
	AtorTipo     string
	AtorID       uuid.UUID
	UsuarioID    uuid.UUID
	Canal        string
	App          string
	AparelhoID   uuid.UUID
	IPMascarado  string
	Evento       string
	Dominio      string
	EntidadeID   uuid.UUID
	Quantidade   *int
	Classes      []string
	FiltrosHash  []byte
	DecisaoID    uuid.UUID
	Motivo       string
	Emergencia   bool
	HashAnterior []byte
	Hash         []byte
}

// Canonico é a forma que entra no hash: cada campo com o tamanho na frente (sem ambiguidade entre «ab»+«c» e «a»+«bc»), na ordem fixa
// das colunas, sem o próprio hash e sem o hash anterior (o hash anterior entra na frente, em CalcularHash). O instante vale em
// microssegundos, que é a precisão da coluna: a linha lida de volta dá o mesmo hash.
func (l Linha) Canonico() []byte {
	var b bytes.Buffer
	campo := func(s string) {
		var n [binary.MaxVarintLen64]byte
		b.Write(n[:binary.PutUvarint(n[:], uint64(len(s)))])
		b.WriteString(s)
	}
	nuuid := func(u uuid.UUID) string {
		if u == uuid.Nil {
			return ""
		}
		return u.String()
	}
	campo(nuuid(l.TenantID))
	campo(strconv.FormatInt(l.Seq, 10))
	campo(nuuid(l.ID))
	campo(strconv.FormatInt(l.CriadoEm.UnixMicro(), 10))
	campo(l.AtorTipo)
	campo(nuuid(l.AtorID))
	campo(nuuid(l.UsuarioID))
	campo(l.Canal)
	campo(l.App)
	campo(nuuid(l.AparelhoID))
	campo(l.IPMascarado)
	campo(l.Evento)
	campo(l.Dominio)
	campo(nuuid(l.EntidadeID))
	if l.Quantidade == nil {
		campo("")
	} else {
		campo("q" + strconv.Itoa(*l.Quantidade))
	}
	campo(strings.Join(l.Classes, ","))
	campo(hex.EncodeToString(l.FiltrosHash))
	campo(nuuid(l.DecisaoID))
	campo(l.Motivo)
	campo(strconv.FormatBool(l.Emergencia))
	return b.Bytes()
}

// CalcularHash é sha256(hash_anterior ‖ canônico(linha)).
func CalcularHash(anterior []byte, l Linha) []byte {
	h := sha256.New()
	h.Write(anterior)
	h.Write(l.Canonico())
	return h.Sum(nil)
}

// HashFiltros resume os filtros de uma consulta sem guardar o valor de nenhum (um filtro pode ser um CPF ou um nome): o sha256 das
// chaves e valores em ordem. Dois pedidos com os mesmos filtros dão o mesmo hash; ninguém volta do hash ao filtro.
func HashFiltros(f map[string]string) []byte {
	if len(f) == 0 {
		return nil
	}
	chaves := make([]string, 0, len(f))
	for k := range f {
		chaves = append(chaves, k)
	}
	sort.Strings(chaves)
	h := sha256.New()
	for _, k := range chaves {
		h.Write([]byte(k))
		h.Write([]byte{0})
		h.Write([]byte(f[k]))
		h.Write([]byte{1})
	}
	return h.Sum(nil)
}
