package segredo

import (
	"fmt"
	"sort"
	"sync"

	"nitrous/api/internal/platform/db"
)

// Linha são as colunas de uma linha (em texto) que o contexto autenticado do segredo usa: a chave primária e as colunas extras.
type Linha map[string]string

// Entrada descreve uma coluna que guarda texto cifrado pelo cofre. Cada pacote que guarda segredo registra as suas (Registrar), e o
// comando «recifrar», a contagem de segredos em chave anterior e o teste de que toda coluna bytea de segredo está listada leem
// daqui: a lista fica num lugar só.
type Entrada struct {
	Tabela string
	Coluna string
	// PK são as colunas da chave primária (uma ou mais): identificam a linha na regravação.
	PK []string
	// Extras são outras colunas que o contexto usa (por exemplo, tenant_id).
	Extras []string
	// Rotulo é o rótulo da subchave (Cofre.Derivar) do pacote; vazio quando o pacote usa a chave mestra.
	Rotulo string
	// Prefixo é o número de bytes que o pacote põe antes do texto do cofre (o 2FA grava 1 byte de formato). O id da chave fica logo depois.
	Prefixo int
	// Contexto devolve o dado autenticado exatamente como o pacote o usa ao cifrar e decifrar.
	Contexto func(Linha) string
}

// Nome identifica a entrada: «tabela.coluna».
func (e Entrada) Nome() string { return e.Tabela + "." + e.Coluna }

var (
	registroMu sync.Mutex
	registro   = map[string]Entrada{}
)

// Registrar inclui uma coluna no registro. Entra em pânico se a entrada for inválida ou repetida (erro de programação, na subida).
func Registrar(e Entrada) {
	if !db.EhIdentificador(e.Tabela) || !db.EhIdentificador(e.Coluna) || len(e.PK) == 0 || e.Contexto == nil || e.Prefixo < 0 {
		panic("segredo.Registrar: entrada inválida: " + e.Nome())
	}
	for _, c := range append(append([]string{}, e.PK...), e.Extras...) {
		if !db.EhIdentificador(c) {
			panic("segredo.Registrar: coluna inválida em " + e.Nome() + ": " + c)
		}
	}
	registroMu.Lock()
	defer registroMu.Unlock()
	if _, dup := registro[e.Nome()]; dup {
		panic(fmt.Sprintf("segredo.Registrar: %s já registrada", e.Nome()))
	}
	registro[e.Nome()] = e
}

// Registro devolve as colunas cifradas registradas, em ordem de nome.
func Registro() []Entrada {
	registroMu.Lock()
	defer registroMu.Unlock()
	out := make([]Entrada, 0, len(registro))
	for _, e := range registro {
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Nome() < out[j].Nome() })
	return out
}
