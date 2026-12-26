package estoque

import (
	"context"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/anexo"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/perms"
)

// EST-06: «Cobertura de contagem»: de cada classe da Curva ABC, quantos produtos foram contados dentro da frequência da contagem cíclica
// (freq_a_dias, freq_b_dias, freq_c_dias). Usa a mesma classe (Service.ClasseABC) e a mesma última contagem fechada da rodada.

type CiclicaCoberturaClasse struct {
	Classe    string `json:"classe" enum:"A,B,C"`
	Dias      int    `json:"dias" doc:"Frequência da classe"`
	Itens     int    `json:"itens"`
	NoPrazo   int    `json:"no_prazo" doc:"Contados dentro da frequência"`
	Pct       string `json:"pct" doc:"% contado no prazo (1 casa)"`
	Atrasados int    `json:"atrasados" doc:"Fora da frequência (nunca contados ou contados há mais dias que a frequência)"`
}

type CiclicaCobertura struct {
	LojaID  uuid.UUID                `json:"loja_id"`
	Ligado  bool                     `json:"ligado"`
	Classes []CiclicaCoberturaClasse `json:"classes"`
	Itens   int                      `json:"itens"`
	NoPrazo int                      `json:"no_prazo"`
	Pct     string                   `json:"pct"`
}

// EST-06c: lista dos atrasados. Mesma regra da cobertura: atrasado é quem não foi contado dentro da frequência da sua classe.
type CiclicaAtrasado struct {
	ItemID         uuid.UUID  `json:"item_id"`
	Nome           string     `json:"nome"`
	Variacao       string     `json:"variacao"`
	Codigo         string     `json:"codigo"`
	Classe         string     `json:"classe" enum:"A,B,C"`
	Dias           int        `json:"dias" doc:"Frequência da classe"`
	UltimaContagem *time.Time `json:"ultima_contagem" doc:"Vazio = nunca contado"`
	DiasAtraso     *int       `json:"dias_atraso" doc:"Dias além da frequência; vazio = nunca contado"`
	FotoID         *uuid.UUID `json:"foto_id,omitempty" required:"false" doc:"Foto principal do produto"`
}

type FiltroCiclicaAtrasados struct {
	LojaID  string `query:"loja_id" doc:"Padrão: loja atual"`
	Classe  string `query:"classe" enum:"A,B,C," doc:"Vazio = todas"`
	Ordem   string `query:"ordem" enum:"atraso,nome," doc:"atraso (padrão): nunca contados primeiro, depois o mais atrasado; nome: A-Z"`
	Page    int    `query:"page" default:"1" minimum:"1"`
	PerPage int    `query:"per_page" minimum:"1" maximum:"500"`
}

// CiclicaCoberturaLista é o que o MCP e a tela leem: a cobertura por classe e uma página dos atrasados.
type CiclicaCoberturaLista struct {
	Cobertura CiclicaCobertura        `json:"cobertura"`
	Atrasados Pagina[CiclicaAtrasado] `json:"atrasados"`
}

type linhaCobertura struct {
	id                     uuid.UUID
	nome, variacao, codigo string
	classe                 string
	ultima                 *time.Time
}

func pctCobertura(n, total int) string {
	if total == 0 {
		return "0.0"
	}
	return decimal.NewFromInt(int64(n)).Mul(decimal.NewFromInt(100)).Div(decimal.NewFromInt(int64(total))).StringFixed(1)
}

// coberturaDe é a regra pura: conta, por classe, quem foi contado dentro da frequência e devolve os atrasados (nunca contados primeiro,
// depois o mais antigo; nome e id desempatam).
func coberturaDe(linhas []linhaCobertura, cfg CiclicaConfig, agora time.Time) ([]CiclicaCoberturaClasse, []CiclicaAtrasado) {
	por := map[string]*CiclicaCoberturaClasse{}
	for _, k := range []string{"A", "B", "C"} {
		por[k] = &CiclicaCoberturaClasse{Classe: k, Dias: cfg.diasDa(k)}
	}
	atrasados := []CiclicaAtrasado{}
	for _, l := range linhas {
		k := l.classe
		if por[k] == nil {
			k = "C"
		}
		c := por[k]
		c.Itens++
		if l.ultima != nil && l.ultima.After(menosDias(agora, c.Dias)) {
			c.NoPrazo++
			continue
		}
		c.Atrasados++
		a := CiclicaAtrasado{ItemID: l.id, Nome: l.nome, Variacao: l.variacao, Codigo: l.codigo, Classe: k, Dias: c.Dias, UltimaContagem: l.ultima}
		if l.ultima != nil {
			d := int(agora.Sub(*l.ultima).Hours()/24) - c.Dias
			if d < 0 {
				d = 0
			}
			a.DiasAtraso = &d
		}
		atrasados = append(atrasados, a)
	}
	sort.SliceStable(atrasados, func(i, j int) bool {
		a, b := atrasados[i], atrasados[j]
		if c := compararUltimaContagem(a.UltimaContagem, b.UltimaContagem); c != 0 {
			return c < 0
		}
		if a.Nome != b.Nome {
			return a.Nome < b.Nome
		}
		return a.ItemID.String() < b.ItemID.String()
	})
	out := make([]CiclicaCoberturaClasse, 0, 3)
	for _, k := range []string{"A", "B", "C"} {
		c := por[k]
		c.Pct = pctCobertura(c.NoPrazo, c.Itens)
		out = append(out, *c)
	}
	return out, atrasados
}

// carregarCobertura lê os produtos da loja com a classe e a última contagem fechada (mesma CTE da rodada) e aplica coberturaDe.
func (s *Service) carregarCobertura(ctx context.Context, tx pgx.Tx, loja uuid.UUID) (CiclicaCobertura, []CiclicaAtrasado, error) {
	cfg, err := carregarCiclicaConfig(ctx, tx, loja)
	if err != nil {
		return CiclicaCobertura{}, nil, err
	}
	classes, err := s.classesDaLoja(ctx, tx, loja)
	if err != nil {
		return CiclicaCobertura{}, nil, err
	}
	rows, err := tx.Query(ctx, `WITH `+sqlUltimaContagem+`
		SELECT i.id, i.nome, coalesce(i.variacao, ''), coalesce(i.codigo, ''), u.fechada_em FROM itens i JOIN item_lojas il ON il.item_id = i.id AND il.loja_id = $1 LEFT JOIN ult u ON u.item_id = i.id
		WHERE `+sqlFolhaContavel, loja)
	if err != nil {
		return CiclicaCobertura{}, nil, err
	}
	defer rows.Close()
	var linhas []linhaCobertura
	for rows.Next() {
		var l linhaCobertura
		if err := rows.Scan(&l.id, &l.nome, &l.variacao, &l.codigo, &l.ultima); err != nil {
			return CiclicaCobertura{}, nil, err
		}
		if l.classe = classes[l.id]; l.classe == "" {
			l.classe = "C"
		}
		linhas = append(linhas, l)
	}
	if err := rows.Err(); err != nil {
		return CiclicaCobertura{}, nil, err
	}
	cs, atrasados := coberturaDe(linhas, cfg, time.Now())
	out := CiclicaCobertura{LojaID: loja, Ligado: cfg.Ligado, Classes: cs}
	for _, c := range cs {
		out.Itens += c.Itens
		out.NoPrazo += c.NoPrazo
	}
	out.Pct = pctCobertura(out.NoPrazo, out.Itens)
	return out, atrasados, nil
}

func (s *Service) CoberturaCiclica(ctx context.Context, lojaID string) (CiclicaCobertura, error) {
	if err := perms.Require(ctx, permContagemVer); err != nil {
		return CiclicaCobertura{}, err
	}
	var out CiclicaCobertura
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		loja, err := lojaDe(ctx, tx, lojaID)
		if err != nil {
			return err
		}
		out, _, err = s.carregarCobertura(ctx, tx, loja)
		return err
	})
	return out, err
}

// AtrasadosCiclica lista (paginada, filtrada por classe) os produtos fora da frequência.
func (s *Service) AtrasadosCiclica(ctx context.Context, fl FiltroCiclicaAtrasados) (Pagina[CiclicaAtrasado], error) {
	r, err := s.CoberturaCiclicaLista(ctx, fl)
	return r.Atrasados, err
}

// CoberturaCiclicaLista devolve a cobertura por classe e a página de atrasados na mesma leitura (MCP e tela).
func (s *Service) CoberturaCiclicaLista(ctx context.Context, fl FiltroCiclicaAtrasados) (CiclicaCoberturaLista, error) {
	if err := perms.Require(ctx, permContagemVer); err != nil {
		return CiclicaCoberturaLista{}, err
	}
	if fl.Classe != "" && fl.Classe != "A" && fl.Classe != "B" && fl.Classe != "C" {
		return CiclicaCoberturaLista{}, apperr.InvalidMsg("classe deve ser A, B ou C")
	}
	page, per := s.paginar(ctx, fl.Page, fl.PerPage)
	var out CiclicaCoberturaLista
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		loja, err := lojaDe(ctx, tx, fl.LojaID)
		if err != nil {
			return err
		}
		cob, todos, err := s.carregarCobertura(ctx, tx, loja)
		if err != nil {
			return err
		}
		sel := todos[:0:0]
		for _, a := range todos {
			if fl.Classe == "" || a.Classe == fl.Classe {
				sel = append(sel, a)
			}
		}
		if fl.Ordem == "nome" {
			sort.SliceStable(sel, func(i, j int) bool {
				if sel[i].Nome != sel[j].Nome {
					return sel[i].Nome < sel[j].Nome
				}
				return sel[i].ItemID.String() < sel[j].ItemID.String()
			})
		}
		ini, fim := (page-1)*per, page*per //janela:ok fatia em memória da lista já montada, não é SQL
		if ini > len(sel) {
			ini = len(sel)
		}
		if fim > len(sel) {
			fim = len(sel)
		}
		out = CiclicaCoberturaLista{Cobertura: cob, Atrasados: Pagina[CiclicaAtrasado]{Items: sel[ini:fim], Total: len(sel), Page: page, PerPage: per}}
		return anexo.PreencherFotos(ctx, tx, out.Atrasados.Items, func(l *CiclicaAtrasado) (uuid.UUID, **uuid.UUID) { return l.ItemID, &l.FotoID })
	})
	return out, err
}
