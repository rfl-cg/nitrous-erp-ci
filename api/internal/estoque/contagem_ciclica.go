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
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
)

// EST-01: contagem cíclica. Em vez de parar a loja para o balanço, o sistema sugere uma rodada pequena por semana:
//   - classe A da Curva ABC a cada freq_a_dias (30), B a cada freq_b_dias (90), C a cada freq_c_dias (180). A classe vem da Curva ABC de
//     produtos (relatorios.ClassesABCProdutos, injetada em Service.ClasseABC porque relatorios importa estoque); produto sem venda
//     nos últimos 12 meses conta como C;
//   - produtos que divergiram na última contagem e produtos de saldo negativo, de novo depois de divergencia_dias (14);
//   - a data da última contagem é a de qualquer contagem fechada (contagens/contagem_itens do LX-08, manual ou cíclica): contar tudo
//     à mão também adia a sugestão. Contagem desfeita ou cancelada não conta.
//
// A gerência aceita a rodada e ela vira uma contagem comum (inserirContagem, leitor, contagem cega, aprovação e ajuste por
// movimento.Aplicar ao fechar). Desligada por padrão: sem configuração da loja nada é sugerido.

// ClassificadorABC devolve a classe (A, B ou C) de cada produto vendido na loja: é a Curva ABC de produtos do módulo Relatórios.
type ClassificadorABC func(ctx context.Context, tx pgx.Tx, loja uuid.UUID) (map[uuid.UUID]string, error)

const (
	CiclicaMotivoNegativo    = "saldo_negativo"
	CiclicaMotivoDivergencia = "divergencia"
	CiclicaMotivoCurva       = "curva"
)

type CiclicaConfig struct {
	LojaID          uuid.UUID `json:"loja_id"`
	Ligado          bool      `json:"ligado" doc:"Desativada por padrão"`
	FreqADias       int       `json:"freq_a_dias" doc:"Classe A: contar novamente depois de tantos dias (padrão 30)"`
	FreqBDias       int       `json:"freq_b_dias" doc:"Classe B (padrão 90)"`
	FreqCDias       int       `json:"freq_c_dias" doc:"Classe C e produto sem venda (padrão 180)"`
	DivergenciaDias int       `json:"divergencia_dias" doc:"Produto com diferença na última contagem ou saldo negativo volta depois de tantos dias (padrão 14)"`
	TamanhoRodada   int       `json:"tamanho_rodada" doc:"Máximo de produtos por rodada (padrão 30)"`
	DiaSemana       int       `json:"dia_semana" doc:"Dia da semana em que o aviso da rodada é enviado, 1 = segunda … 7 = domingo (padrão 1)"`
}

type CiclicaConfigInput struct {
	LojaID          string `json:"loja_id,omitempty" required:"false" doc:"Padrão: a loja atual"`
	Ligado          bool   `json:"ligado"`
	FreqADias       int    `json:"freq_a_dias" minimum:"1" maximum:"730"`
	FreqBDias       int    `json:"freq_b_dias" minimum:"1" maximum:"730"`
	FreqCDias       int    `json:"freq_c_dias" minimum:"1" maximum:"730"`
	DivergenciaDias int    `json:"divergencia_dias" minimum:"1" maximum:"730"`
	TamanhoRodada   int    `json:"tamanho_rodada" minimum:"1" maximum:"200"`
	DiaSemana       int    `json:"dia_semana,omitempty" required:"false" minimum:"1" maximum:"7" doc:"1 = segunda … 7 = domingo. Vazio mantém o dia atual (padrão 1)"`
}

type CiclicaItem struct {
	ItemID         uuid.UUID  `json:"item_id"`
	Nome           string     `json:"nome"`
	Variacao       string     `json:"variacao"`
	Codigo         string     `json:"codigo"`
	Unidade        string     `json:"unidade"`
	Classe         string     `json:"classe" enum:"A,B,C"`
	Motivo         string     `json:"motivo" enum:"saldo_negativo,divergencia,curva"`
	UltimaContagem *time.Time `json:"ultima_contagem" required:"false" doc:"Fechamento da última contagem que incluiu o produto; vazio: nunca contado"`
	Movimentou     bool       `json:"movimentou" doc:"EST-06: houve movimento de estoque (venda, compra, ajuste…) depois da última contagem"`
	Localizacao    string     `json:"localizacao,omitempty" required:"false" doc:"Localização no estoque (apenas com a chave ativada)"`
	FotoID         *uuid.UUID `json:"foto_id,omitempty" required:"false" doc:"Foto principal do produto"`
}

type CiclicaSugestao struct {
	LojaID           uuid.UUID     `json:"loja_id"`
	Config           CiclicaConfig `json:"config"`
	Itens            []CiclicaItem `json:"itens" doc:"A rodada: no máximo tamanho_rodada produtos, na ordem de prioridade (saldo negativo, divergência, classe A, B, C)"`
	Vencidos         int           `json:"vencidos" doc:"Quantos produtos estão com contagem pendente (a rodada inclui os primeiros)"`
	ContagemAbertaID *uuid.UUID    `json:"contagem_aberta_id" required:"false" doc:"Há contagem aberta na loja: termine antes de gerar outra rodada"`
	CalculadaEm      time.Time     `json:"calculada_em"`
}

type CiclicaAceiteInput struct {
	LojaID  string      `json:"loja_id,omitempty" required:"false" doc:"Padrão: a loja atual"`
	ItemIDs []uuid.UUID `json:"item_ids,omitempty" required:"false" maxItems:"200" doc:"Aceitar só parte da rodada sugerida (padrão: a rodada toda)"`
}

type ContagemSugerido struct {
	ItemID   uuid.UUID `json:"item_id"`
	Nome     string    `json:"nome"`
	Variacao string    `json:"variacao"`
	Codigo   string    `json:"codigo"`
	Classe   string    `json:"classe"`
	Motivo   string    `json:"motivo"`
	Contado  bool      `json:"contado" doc:"Já tem leitura nesta contagem"`
	// EST-06
	ContadoAntes *time.Time `json:"contado_antes" required:"false" doc:"Última contagem do produto antes desta rodada; vazio: nunca contado"`
	Movimentou   bool       `json:"movimentou" doc:"Houve movimento de estoque depois da última contagem (aviso: o saldo no bip continua refeito pela contagem)"`
	Localizacao  string     `json:"localizacao,omitempty" required:"false" doc:"Localização no estoque (apenas com a chave ativada)"`
	FotoID       *uuid.UUID `json:"foto_id,omitempty" required:"false" doc:"Foto principal do produto"`
}

func ciclicaPadrao(loja uuid.UUID) CiclicaConfig {
	return CiclicaConfig{LojaID: loja, FreqADias: 30, FreqBDias: 90, FreqCDias: 180, DivergenciaDias: 14, TamanhoRodada: 30, DiaSemana: 1}
}

func carregarCiclicaConfig(ctx context.Context, tx pgx.Tx, loja uuid.UUID) (CiclicaConfig, error) {
	c := ciclicaPadrao(loja)
	err := tx.QueryRow(ctx, `SELECT ligado, freq_a_dias, freq_b_dias, freq_c_dias, divergencia_dias, tamanho_rodada, dia_semana FROM contagem_ciclica_config WHERE loja_id = $1`, loja).
		Scan(&c.Ligado, &c.FreqADias, &c.FreqBDias, &c.FreqCDias, &c.DivergenciaDias, &c.TamanhoRodada, &c.DiaSemana)
	if err == pgx.ErrNoRows {
		return c, nil
	}
	return c, err
}

func (s *Service) ObterCiclicaConfig(ctx context.Context, lojaID string) (CiclicaConfig, error) {
	if err := perms.Require(ctx, permContagemVer); err != nil {
		return CiclicaConfig{}, err
	}
	var out CiclicaConfig
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		loja, err := lojaDe(ctx, tx, lojaID)
		if err != nil {
			return err
		}
		out, err = carregarCiclicaConfig(ctx, tx, loja)
		return err
	})
	return out, err
}

func (s *Service) SalvarCiclicaConfig(ctx context.Context, in CiclicaConfigInput) (CiclicaConfig, error) {
	if err := perms.Require(ctx, permContagemGerir); err != nil {
		return CiclicaConfig{}, err
	}
	f := apperr.Fields{}
	for campo, v := range map[string]int{"freq_a_dias": in.FreqADias, "freq_b_dias": in.FreqBDias, "freq_c_dias": in.FreqCDias, "divergencia_dias": in.DivergenciaDias} {
		if v < 1 || v > 730 {
			f[campo] = "Informe de 1 a 730 dias."
		}
	}
	if in.TamanhoRodada < 1 || in.TamanhoRodada > 200 {
		f["tamanho_rodada"] = "Informe de 1 a 200 produtos."
	}
	if in.DiaSemana < 0 || in.DiaSemana > 7 {
		f["dia_semana"] = "Escolha de 1 (segunda) a 7 (domingo)."
	}
	if len(f) > 0 {
		return CiclicaConfig{}, apperr.Invalid(f)
	}
	var out CiclicaConfig
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		loja, err := lojaDe(ctx, tx, in.LojaID)
		if err != nil {
			return err
		}
		// dia_semana vazio (0) mantém o dia já salvo; sem linha ainda, vale a segunda-feira.
		if _, err := tx.Exec(ctx, `INSERT INTO contagem_ciclica_config (loja_id, ligado, freq_a_dias, freq_b_dias, freq_c_dias, divergencia_dias, tamanho_rodada, dia_semana)
			VALUES ($1, $2, $3, $4, $5, $6, $7, greatest($8::int, 1))
			ON CONFLICT (loja_id) DO UPDATE SET ligado = $2, freq_a_dias = $3, freq_b_dias = $4, freq_c_dias = $5, divergencia_dias = $6, tamanho_rodada = $7,
				dia_semana = CASE WHEN $8::int = 0 THEN contagem_ciclica_config.dia_semana ELSE $8::int END, updated_at = now()`,
			loja, in.Ligado, in.FreqADias, in.FreqBDias, in.FreqCDias, in.DivergenciaDias, in.TamanhoRodada, in.DiaSemana); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "contagem_ciclica_config", loja, "salva", map[string]any{"ligado": in.Ligado, "tamanho_rodada": in.TamanhoRodada}); err != nil {
			return err
		}
		out, err = carregarCiclicaConfig(ctx, tx, loja)
		return err
	})
	return out, err
}

// ---------- a escolha da rodada ----------

// candidatoCiclico é um produto da loja com o que a contagem anterior deixou.
type candidatoCiclico struct {
	item   CiclicaItem
	ultima *time.Time
	ajuste decimal.Decimal // diferença da última contagem (0 = bateu ou nunca contado)
	saldo  decimal.Decimal
	classe string
}

func (c CiclicaConfig) diasDa(classe string) int {
	switch classe {
	case "A":
		return c.FreqADias
	case "B":
		return c.FreqBDias
	}
	return c.FreqCDias
}

func menosDias(t time.Time, dias int) time.Time { return t.AddDate(0, 0, -dias) }

// compararUltimaContagem ordena «quem nunca foi contado primeiro, depois o mais antigo» (negativo: a vem antes; 0: empate). Serve à rodada e à cobertura.
func compararUltimaContagem(a, b *time.Time) int {
	switch {
	case a == nil && b == nil:
		return 0
	case a == nil:
		return -1
	case b == nil:
		return 1
	}
	return a.Compare(*b)
}

// escolherRodada é a regra pura: decide quem está devendo contagem e por quê, ordena por prioridade e corta no tamanho da rodada.
// Prioridade: saldo negativo, divergência anterior, classe A, B, C; dentro de cada uma, quem nunca foi contado e depois o mais antigo.
func escolherRodada(cs []candidatoCiclico, cfg CiclicaConfig, agora time.Time) (rodada []CiclicaItem, vencidos int) {
	type devido struct {
		item CiclicaItem
		rank int
	}
	var ds []devido
	for _, c := range cs {
		it := c.item
		if c.classe != "A" && c.classe != "B" && c.classe != "C" {
			c.classe = "C" // fora de A/B/C (vazia, minúscula, D…) vale C, como em sugerirCiclica
		}
		it.Classe, it.UltimaContagem = c.classe, c.ultima
		recente := c.ultima != nil && c.ultima.After(menosDias(agora, cfg.DivergenciaDias))
		switch {
		case c.saldo.IsNegative() && !recente:
			it.Motivo = CiclicaMotivoNegativo
			ds = append(ds, devido{it, 0})
		case c.ultima != nil && !c.ajuste.IsZero() && !recente:
			it.Motivo = CiclicaMotivoDivergencia
			ds = append(ds, devido{it, 1})
		case c.ultima == nil || !c.ultima.After(menosDias(agora, cfg.diasDa(c.classe))):
			it.Motivo = CiclicaMotivoCurva
			ds = append(ds, devido{it, 2 + int(c.classe[0]-'A')})
		}
	}
	sort.SliceStable(ds, func(i, j int) bool {
		a, b := ds[i], ds[j]
		if a.rank != b.rank {
			return a.rank < b.rank
		}
		if c := compararUltimaContagem(a.item.UltimaContagem, b.item.UltimaContagem); c != 0 {
			return c < 0
		}
		return a.item.Nome < b.item.Nome
	})
	vencidos = len(ds)
	rodada = make([]CiclicaItem, 0, cfg.TamanhoRodada)
	for _, d := range ds {
		if len(rodada) >= cfg.TamanhoRodada {
			break
		}
		rodada = append(rodada, d.item)
	}
	return rodada, vencidos
}

// sqlUltimaContagem é a CTE `ult` (loja em $1): o fechamento e o ajuste da última contagem fechada de cada produto. Serve à rodada e à cobertura.
const sqlUltimaContagem = `ult AS (
			SELECT DISTINCT ON (ci.item_id) ci.item_id, c.fechada_em, coalesce(ci.ajuste, 0) ajuste
			FROM contagem_itens ci JOIN contagens c ON c.id = ci.contagem_id
			WHERE c.loja_id = $1 AND c.status = 'fechada' AND ci.contado IS NOT NULL
			ORDER BY ci.item_id, c.fechada_em DESC)`

// ciclicaCacheABC é por quanto tempo a classe da Curva ABC de uma loja é reaproveitada (a curva é de 12 meses e pesa na leitura).
const ciclicaCacheABC = 5 * time.Minute

type classesEm struct {
	em      time.Time
	classes map[uuid.UUID]string
}

func (s *Service) classesDaLoja(ctx context.Context, tx pgx.Tx, loja uuid.UUID) (map[uuid.UUID]string, error) {
	if s.ClasseABC == nil {
		return map[uuid.UUID]string{}, nil
	}
	if v, ok := s.classesABC.Load(loja); ok {
		if c := v.(classesEm); time.Since(c.em) < ciclicaCacheABC {
			return c.classes, nil
		}
	}
	classes, err := s.ClasseABC(ctx, tx, loja)
	if err != nil {
		return nil, err
	}
	s.classesABC.Store(loja, classesEm{time.Now(), classes})
	return classes, nil
}

// sugerirCiclica calcula a rodada da loja agora: classe da Curva ABC (uma chamada, em Service.ClasseABC), última contagem fechada de
// cada produto (contagem_itens) e saldo atual.
func (s *Service) sugerirCiclica(ctx context.Context, tx pgx.Tx, loja uuid.UUID, agora time.Time) (CiclicaSugestao, error) {
	cfg, err := carregarCiclicaConfig(ctx, tx, loja)
	if err != nil {
		return CiclicaSugestao{}, err
	}
	out := CiclicaSugestao{LojaID: loja, Config: cfg, Itens: []CiclicaItem{}, CalculadaEm: agora}
	var aberta uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT id FROM contagens WHERE loja_id = $1 AND status = 'aberta' ORDER BY iniciada_em DESC LIMIT 1`, loja).Scan(&aberta); err == nil {
		out.ContagemAbertaID = &aberta
	} else if err != pgx.ErrNoRows {
		return out, err
	}
	if !cfg.Ligado || out.ContagemAbertaID != nil {
		return out, nil
	}
	classes, err := s.classesDaLoja(ctx, tx, loja)
	if err != nil {
		return out, err
	}
	minimo := cfg.DivergenciaDias
	for _, d := range []int{cfg.FreqADias, cfg.FreqBDias, cfg.FreqCDias} {
		if d < minimo {
			minimo = d
		}
	}
	// Só entram os que nunca foram contados ou foram contados antes da menor janela; a regra fina é de escolherRodada.
	rows, err := tx.Query(ctx, `WITH `+sqlUltimaContagem+`
		SELECT i.id, i.nome, coalesce(i.variacao, ''), i.codigo, coalesce(un.sigla, ''), il.atual, u.fechada_em, coalesce(u.ajuste, 0),
			u.fechada_em IS NOT NULL AND EXISTS (SELECT 1 FROM estoque_movimentos m WHERE m.item_id = i.id AND m.loja_id = $1 AND m.created_at > u.fechada_em),
			app_localizacao_estoque(i.id)
		FROM itens i JOIN item_lojas il ON il.item_id = i.id AND il.loja_id = $1
		LEFT JOIN unidades un ON un.id = i.unidade_id LEFT JOIN ult u ON u.item_id = i.id
		WHERE `+sqlFolhaContavel+` AND (u.fechada_em IS NULL OR u.fechada_em <= $2 OR il.atual < 0)`,
		loja, menosDias(agora, minimo))
	if err != nil {
		return out, err
	}
	defer rows.Close()
	var cands []candidatoCiclico
	for rows.Next() {
		var c candidatoCiclico
		if err := rows.Scan(&c.item.ItemID, &c.item.Nome, &c.item.Variacao, &c.item.Codigo, &c.item.Unidade, &c.saldo, &c.ultima, &c.ajuste, &c.item.Movimentou, &c.item.Localizacao); err != nil {
			return out, err
		}
		if c.classe = classes[c.item.ItemID]; c.classe == "" {
			c.classe = "C"
		}
		cands = append(cands, c)
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	out.Itens, out.Vencidos = escolherRodada(cands, cfg, agora)
	return out, anexo.PreencherFotos(ctx, tx, out.Itens, func(l *CiclicaItem) (uuid.UUID, **uuid.UUID) { return l.ItemID, &l.FotoID })
}

// SugestaoCiclica é a rodada da semana da loja (só leitura; também é a ferramenta MCP sugestao_contagem_ciclica).
func (s *Service) SugestaoCiclica(ctx context.Context, lojaID string) (CiclicaSugestao, error) {
	if err := perms.Require(ctx, permContagemVer); err != nil {
		return CiclicaSugestao{}, err
	}
	var out CiclicaSugestao
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		loja, err := lojaDe(ctx, tx, lojaID)
		if err != nil {
			return err
		}
		out, err = s.sugerirCiclica(ctx, tx, loja, time.Now())
		return err
	})
	return out, err
}

// AceitarCiclica gera a contagem da rodada: recalcula a sugestão (nunca confia na lista do cliente), abre a contagem pelo mesmo
// caminho da abertura manual e guarda os produtos da rodada. O ajuste continua sendo o do fechamento da contagem.
func (s *Service) AceitarCiclica(ctx context.Context, in CiclicaAceiteInput) (ContagemDetalhe, error) {
	// ver também: quem aceita enxerga a rodada que está aceitando.
	if err := perms.Require(ctx, permContagemGerir); err != nil {
		return ContagemDetalhe{}, err
	}
	if err := perms.Require(ctx, permContagemVer); err != nil {
		return ContagemDetalhe{}, err
	}
	var out ContagemDetalhe
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		loja, err := lojaDe(ctx, tx, in.LojaID)
		if err != nil {
			return err
		}
		// Duas pessoas aceitando ao mesmo tempo: a segunda enxerga a contagem aberta da primeira.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 877))`, "ciclica:"+loja.String()); err != nil {
			return err
		}
		sug, err := s.sugerirCiclica(ctx, tx, loja, time.Now())
		if err != nil {
			return err
		}
		switch {
		case !sug.Config.Ligado:
			return apperr.Conflict("A contagem cíclica está desativada nesta loja.")
		case sug.ContagemAbertaID != nil:
			return apperr.Conflict("Já existe uma contagem aberta nesta loja. Feche ou cancele antes de gerar outra rodada.")
		case len(sug.Itens) == 0:
			return apperr.Conflict("Nenhum produto com contagem pendente no momento.")
		}
		itens := sug.Itens
		if len(in.ItemIDs) > 0 {
			querem := map[uuid.UUID]bool{}
			for _, id := range in.ItemIDs {
				querem[id] = true
			}
			itens = itens[:0:0]
			for _, it := range sug.Itens {
				if querem[it.ItemID] {
					itens = append(itens, it)
					delete(querem, it.ItemID)
				}
			}
			if len(querem) > 0 {
				return apperr.Invalid(map[string]string{"item_ids": "Há produtos que não fazem parte da rodada sugerida."})
			}
		}
		id, err := inserirContagem(ctx, tx, ContagemInput{
			Nome: "Contagem cíclica de " + br.DataBREm(sug.CalculadaEm), Area: "Rodada cíclica", LojaID: loja.String(),
			Observacao: "Rodada sugerida pela contagem cíclica: " + texto.Plural(len(itens), "produto", "produtos") + "."})
		if err != nil {
			return err
		}
		for i, it := range itens {
			if _, err := tx.Exec(ctx, `INSERT INTO contagem_sugeridos (contagem_id, item_id, classe, motivo, posicao, contado_antes) VALUES ($1, $2, $3, $4, $5, $6)`, id, it.ItemID, it.Classe, it.Motivo, i+1, it.UltimaContagem); err != nil {
				return err
			}
		}
		if err := audit.Log(ctx, tx, "contagem_estoque", id, "ciclica_aceita", map[string]any{"produtos": len(itens)}); err != nil {
			return err
		}
		c, err := carregarContagem(ctx, tx, id, false)
		if err != nil {
			return err
		}
		out, err = montarDetalhe(ctx, tx, c, false)
		return err
	})
	return out, err
}

func sugeridosDaContagem(ctx context.Context, tx pgx.Tx, id uuid.UUID) ([]ContagemSugerido, error) {
	rows, err := tx.Query(ctx, `SELECT i.id, i.nome, coalesce(i.variacao, ''), i.codigo, s.classe, s.motivo,
			EXISTS (SELECT 1 FROM contagem_leituras l WHERE l.contagem_id = s.contagem_id AND l.item_id = s.item_id),
			app_localizacao_estoque(i.id), s.contado_antes,
			s.contado_antes IS NOT NULL AND EXISTS (SELECT 1 FROM estoque_movimentos m WHERE m.item_id = s.item_id AND m.loja_id = c.loja_id AND m.created_at > s.contado_antes)
		FROM contagem_sugeridos s JOIN itens i ON i.id = s.item_id JOIN contagens c ON c.id = s.contagem_id WHERE s.contagem_id = $1 ORDER BY s.posicao, i.nome, i.id`, id)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (ContagemSugerido, error) {
		var x ContagemSugerido
		return x, r.Scan(&x.ItemID, &x.Nome, &x.Variacao, &x.Codigo, &x.Classe, &x.Motivo, &x.Contado, &x.Localizacao, &x.ContadoAntes, &x.Movimentou)
	})
	if out == nil {
		out = []ContagemSugerido{}
	}
	if err == nil {
		err = anexo.PreencherFotos(ctx, tx, out, func(l *ContagemSugerido) (uuid.UUID, **uuid.UUID) { return l.ItemID, &l.FotoID })
	}
	return out, err
}

// rodadaPorContar são os produtos da rodada cíclica que ninguém leu ainda, para quem conta (sem saldo).
func rodadaPorContar(ctx context.Context, tx pgx.Tx, id uuid.UUID) ([]ContagemProduto, error) {
	rows, err := tx.Query(ctx, `SELECT i.id, i.nome, coalesce(i.variacao, ''), i.codigo, coalesce(i.codigo_barras, ''), coalesce(u.sigla, ''), app_localizacao_estoque(i.id)
		FROM contagem_sugeridos s JOIN itens i ON i.id = s.item_id LEFT JOIN unidades u ON u.id = i.unidade_id
		WHERE s.contagem_id = $1 AND NOT EXISTS (SELECT 1 FROM contagem_leituras l WHERE l.contagem_id = s.contagem_id AND l.item_id = s.item_id)
		ORDER BY i.nome, i.id`, id)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (ContagemProduto, error) {
		var c ContagemProduto
		c.Fator = "1"
		return c, r.Scan(&c.ItemID, &c.Nome, &c.Variacao, &c.Codigo, &c.CodigoBarras, &c.Unidade, &c.Localizacao)
	})
	if out == nil {
		out = []ContagemProduto{}
	}
	return out, err
}
