package calendario

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/perms"
)

// Permissao é a que abre o calendário (alternativas, como perms.Require): quem vê as notas, as de serviço ou os relatórios fiscais.
const Permissao = "fiscal.notas.ver|fiscal.nfse.ver|relatorios.fiscal.ver"

// Loja é a loja com o dado fiscal que decide as obrigações.
type Loja struct {
	ID     uuid.UUID `json:"loja_id" doc:"Id da loja"`
	Nome   string    `json:"loja" doc:"Nome da loja"`
	UF     string    `json:"uf" doc:"UF da loja (decide os feriados estaduais)"`
	Regime string    `json:"regime" enum:"simples,normal" doc:"simples = CRT 1 ou 2; normal = CRT 3 (Lucro Presumido ou Real)"`
	Lucro  string    `json:"regime_lucro" doc:"Regime de lucro da loja de regime normal: presumido, real ou vazio (não informado)"`
}

// Obrigacao é uma obrigação de uma loja em uma data.
type Obrigacao struct {
	Regra       string    `json:"regra" doc:"Chave da regra (das_simples, pis_cofins, irpj, csll)"`
	Titulo      string    `json:"titulo"`
	Detalhe     string    `json:"detalhe"`
	LojaID      uuid.UUID `json:"loja_id"`
	Loja        string    `json:"loja"`
	Regime      string    `json:"regime" enum:"simples,normal"`
	Competencia string    `json:"competencia" doc:"Mês a que se refere (AAAA-MM)"`
	Data        string    `json:"data" doc:"Vencimento já ajustado para dia útil (AAAA-MM-DD)"`
	Nominal     string    `json:"nominal" doc:"Data da lei, antes do ajuste (AAAA-MM-DD)"`
	Ajustada    bool      `json:"ajustada" doc:"A data legal coincidiu com fim de semana ou feriado e foi ajustada pela regra da obrigação"`
	FonteURL    string    `json:"fonte_url" doc:"Página oficial onde a regra foi conferida"`
	FonteNorma  string    `json:"fonte_norma" doc:"Lei ou norma, com o artigo"`
	Conferido   string    `json:"conferido_em" doc:"Data da conferência da regra na fonte (AAAA-MM-DD)"`
}

// Lista é a resposta de Listar.
type Lista struct {
	De    string      `json:"de"`
	Ate   string      `json:"ate"`
	Aviso string      `json:"aviso" doc:"Sempre: as datas são um guia, a contabilidade confirma"`
	Itens []Obrigacao `json:"itens"`
}

// Aviso é o texto fixo da tela e do MCP.
const Aviso = "Datas conferidas em fontes oficiais em 04/12/2026; confira com a sua contabilidade. O Nitrous não realiza pagamentos nem envios por esta tela."

// Service lê as lojas da empresa; as regras são a Tabela.
type Service struct{ db *db.DB }

func NewService(d *db.DB) *Service { return &Service{db: d} }

// LojasDoAcesso devolve as lojas com dados fiscais a que o principal tem acesso (RLS cuida da empresa; `lojas`/`filtrar` é o escopo
// de lojas de quem pede). Loja sem CRT conhecido fica de fora.
func LojasDoAcesso(ctx context.Context, tx pgx.Tx, lojas []uuid.UUID, filtrar bool) ([]Loja, error) {
	q := `SELECT l.id, l.nome, f.uf, f.crt::int, f.regime_lucro FROM lojas l JOIN fiscal_lojas f ON f.loja_id = l.id WHERE l.ativo`
	args := []any{}
	if filtrar {
		q += ` AND l.id = ANY($1)`
		args = append(args, lojas)
	}
	rows, err := tx.Query(ctx, q+` ORDER BY l.nome`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Loja
	for rows.Next() {
		var l Loja
		var crt int
		if err := rows.Scan(&l.ID, &l.Nome, &l.UF, &crt, &l.Lucro); err != nil {
			return nil, err
		}
		if l.Regime = RegimeDoCRT(crt); l.Regime != "" {
			out = append(out, l)
		}
	}
	return out, rows.Err()
}

// ParaLojas calcula as obrigações de cada loja no intervalo, por data (e por nome da loja no mesmo dia).
func ParaLojas(lojas []Loja, de, ate string) []Obrigacao {
	var out []Obrigacao
	for _, l := range lojas {
		for _, o := range Calcular(l.Regime, l.Lucro, l.UF, de, ate) {
			out = append(out, Obrigacao{Regra: o.Regra, Titulo: o.Titulo, Detalhe: o.Detalhe, LojaID: l.ID, Loja: l.Nome, Regime: o.Regime,
				Competencia: o.Competencia, Data: o.Data, Nominal: o.Nominal, Ajustada: o.Ajustada,
				FonteURL: o.Fonte.URL, FonteNorma: o.Fonte.Norma, Conferido: o.Fonte.Conferido})
		}
	}
	ordenar(out)
	return out
}

// Listar devolve as obrigações das lojas do acesso entre `de` e `ate` (vazios: hoje e os 30 dias seguintes). `loja` filtra uma loja
// (id ou vazio = todas as do acesso). Exige Permissao.
func (s *Service) Listar(ctx context.Context, de, ate, loja string) (Lista, error) {
	if err := perms.Require(ctx, Permissao); err != nil {
		return Lista{}, err
	}
	if de == "" {
		de = br.Hoje()
	}
	if ate == "" {
		d0, ok := br.DataISOEm(de, br.Fuso)
		if ok {
			ate = d0.AddDate(0, 0, 30).Format(time.DateOnly)
		}
	}
	out := Lista{De: de, Ate: ate, Aviso: Aviso, Itens: []Obrigacao{}}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		sel := "todas"
		if loja != "" {
			sel = loja
		}
		ids, filtrar, err := perms.FiltroLojas(ctx, tx, sel)
		if err != nil {
			return err
		}
		ls, err := LojasDoAcesso(ctx, tx, ids, filtrar)
		if err != nil {
			return err
		}
		out.Itens = append(out.Itens, ParaLojas(ls, de, ate)...)
		return nil
	})
	return out, err
}
