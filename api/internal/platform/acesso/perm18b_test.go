package acesso

import (
	"math/rand"
	"slices"
	"testing"

	"nitrous/api/internal/platform/authctx"
)

// PERM-18b: simulador, visão da pessoa, prévia e explicação saem de Decidir/EmVigor; o bloqueio sai de Projetar + ImpressaoNegada.
// Para qualquer combinação de grupos, ajustes e modos, os dois lados dão a mesma resposta.
// Usa compiladaDe(p).Pode, não TemPerm: este sorteio não pode mexer no contador de divergências que outro teste lê.
func TestAcessoPERM18bImprimirMesmaResposta(t *testing.T) {
	antes := Catalogo()
	recursos := []string{"impa.doc", "impb.doc"}
	var acoes []AcaoInfo
	for _, r := range recursos {
		acoes = append(acoes, NovaAcao(r+".ver", r+".ver", "Teste"), NovaAcao(r+".imprimir", r+".imprimir", "Teste"))
	}
	DefinirCatalogo([]Modulo{{Nome: "Teste", Acoes: acoes}})
	t.Cleanup(func() { DefinirCatalogo(antes) })

	r := rand.New(rand.NewSource(18))
	sorteio := func() []string {
		var out []string
		for _, a := range acoes {
			if r.Intn(3) == 0 {
				out = append(out, string(a.Chave))
			}
		}
		if r.Intn(6) == 0 {
			out = append(out, "impa.*")
		}
		return out
	}
	tipos := []TipoGrupo{TipoPapel, TipoComplemento, TipoRestricao}
	modosPossiveis := []Modo{ModoCompat, ModoSombra, ModoAtivo}
	for i := 0; i < 3000; i++ {
		c := Camadas{Grupos: []GrupoCamada{grupo22("Principal", TipoPapel, true, sorteio(), nil)}}
		for j := r.Intn(3); j > 0; j-- {
			c.Grupos = append(c.Grupos, grupo22("G"+string(rune('A'+j)), tipos[r.Intn(3)], false, sorteio(), sorteio()))
		}
		for _, a := range acoes {
			if n := r.Intn(8); n < 2 {
				c.Ajustes = append(c.Ajustes, AjusteCamada{Acao: string(a.Chave), Efeito: []string{AjusteLiga, AjusteDesliga}[n]})
			}
		}
		modos := map[string]string{"impa": string(modosPossiveis[r.Intn(3)]), "impb": string(modosPossiveis[r.Intn(3)])}
		e := CompilarCamadas(c)
		proj := e.Projetar(c.Grupos[0].Concede, modos)
		p := authctx.Principal{Perms: proj.Perms, PermsNega: proj.Nega, AcessoModos: modos}
		visao := e.Visao(modos)
		for _, rec := range recursos {
			ver, imp := rec+".ver", rec+".imprimir"
			bloqueio := compiladaDe(p).Pode(ver) && !ImpressaoNegada(p, imp)
			linha := visao[slices.IndexFunc(visao, func(l AcessoLinhaEfetiva) bool { return l.Chave == imp })]
			if e.EmVigor(imp, modos) != bloqueio || linha.EmVigor != bloqueio {
				t.Fatalf("caso %d %s: em vigor=%v visão=%v, bloqueio=%v; camadas %+v modos %v", i, imp, e.EmVigor(imp, modos), linha.EmVigor, bloqueio, c, modos)
			}
			v := e.Decidir(imp)
			if linha.Novo != v.Permitido || linha.Codigo != v.Codigo || linha.Origem != v.Origem {
				t.Fatalf("caso %d %s: visão %+v difere da decisão %+v", i, imp, linha, v)
			}
			// a configuração nova (simulador, explicação) é o que passaria a bloquear com o módulo ativo
			ligado := e.Projetar(c.Grupos[0].Concede, map[string]string{"*": string(ModoAtivo)})
			q := authctx.Principal{Perms: ligado.Perms, PermsNega: ligado.Nega, AcessoModos: map[string]string{"*": string(ModoAtivo)}}
			if compiladaDe(q).Pode(ver) && v.Permitido == ImpressaoNegada(q, imp) {
				t.Fatalf("caso %d %s: decisão %+v difere do bloqueio ativo; camadas %+v", i, imp, v, c)
			}
		}
	}
}
