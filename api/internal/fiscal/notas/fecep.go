package notas

import (
	"embed"
	"encoding/json"
	"strings"
	"sync"

	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/num"
)

// FECEP automático por NCM (X-58). A tabela de cada UF fica em dados/fecep_<UF>.json (versionada com o código) e só vale para
// a UF listada em regrasPorUF com FECEP = true. O FCP do grupo de tributação sempre vence a tabela: campo vazio = automático;
// qualquer valor (inclusive 0) = o do grupo.

//go:embed dados/fecep_*.json
var fecepFS embed.FS

type fecepGrupo struct {
	Codigo          string   `json:"codigo"`
	Nome            string   `json:"nome"`
	BaseLegal       string   `json:"base_legal"`
	NCM             []string `json:"ncm"`
	DescricaoContem []string `json:"descricao_contem"`
	FonteNCM        string   `json:"fonte_ncm"`
	Obs             string   `json:"obs"`
}

type fecepTabela struct {
	UF        string       `json:"uf"`
	BaseLegal string       `json:"base_legal"`
	Aliquota  string       `json:"aliquota"`
	Grupos    []fecepGrupo `json:"grupos"`
}

var (
	fecepOnce    sync.Once
	fecepTabelas map[string]fecepTabela
)

func tabelaFECEP(uf string) (fecepTabela, bool) {
	fecepOnce.Do(func() {
		fecepTabelas = map[string]fecepTabela{}
		entradas, _ := fecepFS.ReadDir("dados")
		for _, e := range entradas {
			b, err := fecepFS.ReadFile("dados/" + e.Name())
			if err != nil {
				continue
			}
			var t fecepTabela
			if json.Unmarshal(b, &t) == nil && t.UF != "" {
				fecepTabelas[t.UF] = t
			}
		}
	})
	t, ok := fecepTabelas[uf]
	return t, ok
}

func minusculaSemAcento(s string) string { return br.SemAcento(strings.ToLower(s)) }

// FECEPDoNCM devolve o grupo do FECEP da UF para o NCM (e a descrição, nos grupos de NCM ambíguo), ou nil.
func FECEPDoNCM(uf, ncm, descricao string) (*fecepGrupo, string) {
	t, ok := tabelaFECEP(uf)
	if !ok {
		return nil, ""
	}
	ncm = br.Digits(ncm)
	if len(ncm) < 4 {
		return nil, ""
	}
	desc := minusculaSemAcento(descricao)
	for i := range t.Grupos {
		g := &t.Grupos[i]
		for _, prefixo := range g.NCM {
			if !strings.HasPrefix(ncm, prefixo) {
				continue
			}
			if len(g.DescricaoContem) > 0 {
				achou := false
				for _, p := range g.DescricaoContem {
					if strings.Contains(desc, minusculaSemAcento(p)) {
						achou = true
						break
					}
				}
				if !achou {
					continue
				}
			}
			return g, t.Aliquota
		}
	}
	return nil, ""
}

// fecepAutomatico aplica o FECEP da UF do emitente ao item quando o grupo de tributação não informa FCP. Só vale para ICMS próprio
// tributado em operação interna, no regime normal (CRT 2 e 3): no Simples (CSOSN) o FCP não é destacado, e CST de ST (10 e 70)
// exigiriam o FCP-ST, que não é calculado aqui.
func fecepAutomatico(e EntradaCalculo, r RegraTributacao) (*fecepGrupo, string) {
	if !regrasDaUF(e.UFOrigem).FECEP || e.CRT == 1 || e.Interestadual || strings.TrimSpace(r.ICMS.AliquotaFCP) != "" || !num.DecOuZero(r.ICMS.Aliquota).IsPositive() {
		return nil, ""
	}
	switch strings.TrimSpace(r.ICMS.Situacao) {
	case "00", "20": // o Nitrous ainda não emite CST 51 nem 90
	default:
		return nil, ""
	}
	return FECEPDoNCM(e.UFOrigem, e.NCM, e.Descricao)
}
