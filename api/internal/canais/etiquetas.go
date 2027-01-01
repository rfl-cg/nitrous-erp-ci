package canais

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/busca"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/canais/conector"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
	"nitrous/api/internal/platform/token"
)

// Etiquetas de envio em lote (CV-10). O vendedor escolhe os pedidos prontos para enviar, o Nitrous confere no canal quais já têm a
// etiqueta liberada, busca todas numa chamada por conta e guarda o arquivo por 7 dias para imprimir. O que não deu certo volta
// listado, pedido a pedido, e pode ser repetido sem duplicar nada: o mesmo pedido de geração em poucos minutos devolve o mesmo
// arquivo. A lista de separação está em separacao.go. docs/modulos/canais-venda.md §3.9.

const (
	PermPedidosEtiquetar = "canais.pedidos.etiquetar"

	maxPedidosEtiqueta = 200
	validadeEtiqueta   = 7 * 24 * time.Hour
	maxArquivoEtiqueta = 16 << 20        // maior arquivo guardado (bytea); acima disso a geração falha com aviso
	janelaRepeticao    = 2 * time.Minute // o mesmo pedido de geração dentro desta janela devolve o arquivo já gerado
)

// PedidoEtiqueta é uma linha da lista de pedidos para etiquetar.
type PedidoEtiqueta struct {
	ID              uuid.UUID  `json:"id"`
	ContaID         uuid.UUID  `json:"conta_id"`
	Canal           string     `json:"canal"`
	ContaApelido    string     `json:"conta_apelido"`
	ExtPedidoID     string     `json:"ext_pedido_id" doc:"Número do pedido no canal"`
	ExtPackID       string     `json:"ext_pack_id,omitempty"`
	ExtEnvioID      string     `json:"ext_envio_id" doc:"Envio no canal"`
	Comprador       string     `json:"comprador"`
	StatusCanal     string     `json:"status_canal"`
	CriadoNoCanalEm *time.Time `json:"criado_no_canal_em"`
	QtdItens        int        `json:"qtd_itens" doc:"Unidades somadas de todos os itens"`
	Itens           int        `json:"itens" doc:"Linhas de item"`
	Etiqueta        string     `json:"etiqueta" enum:"a_imprimir,gerada,impressa,erro" doc:"a_imprimir: ainda sem etiqueta; gerada: arquivo gerado, falta marcar como impressa; impressa; erro: a última tentativa falhou"`
	EtiquetaErro    string     `json:"etiqueta_erro,omitempty"`
	GeradaEm        *time.Time `json:"gerada_em"`
	ImpressaEm      *time.Time `json:"impressa_em"`
}

type PaginaPedidoEtiqueta struct {
	Items   []PedidoEtiqueta `json:"items"`
	Total   int              `json:"total"`
	Page    int              `json:"page"`
	PerPage int              `json:"per_page"`
}

// FiltroEtiquetas: situacao = a_imprimir | geradas | impressas | com_erro (vazio: todos). De e Ate são datas (AAAA-MM-DD, fuso de
// Brasília) do pedido no canal.
type FiltroEtiquetas struct {
	ContaID  uuid.UUID
	Canal    string
	Situacao string
	De, Ate  string
	Busca    string
	Page     int
	PerPage  int
}

// elegivelEtiqueta é o que faz um pedido aparecer na lista: tem envio no canal e não foi cancelado.
const elegivelEtiqueta = `m.ext_envio_id <> '' AND m.cancelado_em IS NULL AND m.status_canal NOT IN ('cancelado', 'invalido') AND c.situacao <> 'desconectada'`

func validarData(s, campo string) (string, error) {
	if s == "" {
		return "", nil
	}
	if _, ok := br.DataISO(s); !ok {
		return "", apperr.Invalid(map[string]string{campo: br.MsgDataInvalida})
	}
	return s, nil
}

// ListarPedidosEtiqueta lista os pedidos com envio, mais novos primeiro.
func (s *Service) ListarPedidosEtiqueta(ctx context.Context, f FiltroEtiquetas) (PaginaPedidoEtiqueta, error) {
	if err := perms.Require(ctx, PermPedidosVer); err != nil {
		return PaginaPedidoEtiqueta{}, err
	}
	jan := db.NovaJanela(f.Page, f.PerPage, 25, 200)
	f.Page, f.PerPage = jan.Page, jan.Per
	de, err := validarData(f.De, "de")
	if err != nil {
		return PaginaPedidoEtiqueta{}, err
	}
	ate, err := validarData(f.Ate, "ate")
	if err != nil {
		return PaginaPedidoEtiqueta{}, err
	}
	out := PaginaPedidoEtiqueta{Items: []PedidoEtiqueta{}, Page: f.Page, PerPage: f.PerPage}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		lojas, restrito, err := perms.Restrito(ctx, tx)
		if err != nil {
			return err
		}
		c := db.NovasCondicoes(elegivelEtiqueta, pedidoCanalVisivel)
		if f.ContaID != uuid.Nil {
			c.Add("m.conta_id = ?", f.ContaID)
		}
		if f.Canal != "" {
			c.Add("c.canal = ?", f.Canal)
		}
		if err := c.Buscar(ctx, tx, "mkt_pedidos m", busca.Colunas{Texto: []string{"m.comprador_apelido"}, Codigo: []string{"m.ext_pedido_id", "m.ext_pack_id", "m.ext_envio_id"}}, f.Busca); err != nil {
			return err
		}
		c.AddPeriodoDia("m.criado_canal_em", de, ate)
		switch f.Situacao {
		case "":
		case "a_imprimir":
			c.Raw("m.etiqueta_impressa_em IS NULL")
		case "geradas":
			c.Raw("m.etiqueta_gerada_em IS NOT NULL AND m.etiqueta_impressa_em IS NULL")
		case "impressas":
			c.Raw("m.etiqueta_impressa_em IS NOT NULL")
		case "com_erro":
			c.Raw("m.etiqueta_erro <> ''")
		default:
			return apperr.Invalid(map[string]string{"situacao": "Situação inválida."})
		}
		if restrito {
			c.Add("c.loja_id = ANY(?)", lojas)
		}
		w := " WHERE " + strings.Join(c.Onde, " AND ")
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM mkt_pedidos m JOIN mkt_contas c ON c.id = m.conta_id`+w, c.Args...).Scan(&out.Total); err != nil {
			return err
		}
		limite, argsJ := jan.SQLParam(c.Proximo())
		c.Args = append(c.Args, argsJ...)
		rows, err := tx.Query(ctx, `SELECT m.id, m.conta_id, c.canal, c.apelido, m.ext_pedido_id, m.ext_pack_id, m.ext_envio_id, m.comprador_apelido, m.status_canal, m.criado_canal_em,
			m.itens, m.etiqueta_erro, m.etiqueta_gerada_em, m.etiqueta_impressa_em
			FROM mkt_pedidos m JOIN mkt_contas c ON c.id = m.conta_id`+w+` ORDER BY m.criado_canal_em DESC NULLS LAST, m.id`+limite, c.Args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var p PedidoEtiqueta
			var itens []byte
			if err := rows.Scan(&p.ID, &p.ContaID, &p.Canal, &p.ContaApelido, &p.ExtPedidoID, &p.ExtPackID, &p.ExtEnvioID, &p.Comprador, &p.StatusCanal, &p.CriadoNoCanalEm,
				&itens, &p.EtiquetaErro, &p.GeradaEm, &p.ImpressaEm); err != nil {
				return err
			}
			var li []ItemDoPedidoCanal
			_ = json.Unmarshal(itens, &li)
			p.Itens = len(li)
			for _, i := range li {
				p.QtdItens += i.Qtd
			}
			switch {
			case p.ImpressaEm != nil:
				p.Etiqueta = "impressa"
			case p.EtiquetaErro != "":
				p.Etiqueta = "erro"
			case p.GeradaEm != nil:
				p.Etiqueta = "gerada"
			default:
				p.Etiqueta = "a_imprimir"
			}
			out.Items = append(out.Items, p)
		}
		return rows.Err()
	})
	return out, err
}

// ---------- gerar ----------

type GerarEtiquetasIn struct {
	PedidoIDs  []uuid.UUID `json:"pedido_ids" minItems:"1" maxItems:"200" doc:"Pedidos do canal (id de listar pedidos para etiquetar)"`
	Formato    string      `json:"formato,omitempty" required:"false" enum:"pdf,zpl," doc:"pdf (padrão, para impressora comum) ou zpl (impressora térmica Zebra)"`
	Reimprimir bool        `json:"reimprimir,omitempty" required:"false" doc:"Inclui também os pedidos cuja etiqueta já foi marcada como impressa"`
}

// LoteEtiqueta é um arquivo gerado: as etiquetas de uma conta (até o limite do canal por arquivo).
type LoteEtiqueta struct {
	ID        uuid.UUID        `json:"id"`
	ContaID   uuid.UUID        `json:"conta_id"`
	Canal     string           `json:"canal"`
	Formato   string           `json:"formato" enum:"pdf,zpl"`
	Nome      string           `json:"nome" doc:"Nome sugerido do arquivo"`
	Qtd       int              `json:"qtd" doc:"Etiquetas no arquivo"`
	PedidoIDs []uuid.UUID      `json:"pedido_ids" doc:"Pedidos que entraram no arquivo"`
	Falhas    []FalhaEtiqueta  `json:"falhas" doc:"Pedidos desta conta não incluídos"`
	CriadoEm  time.Time        `json:"criado_em"`
	ExpiraEm  time.Time        `json:"expira_em"`
	Repetido  bool             `json:"repetido,omitempty" doc:"Verdadeiro quando é o arquivo de um pedido igual feito há instantes (nada foi pedido novamente ao canal)"`
	Pedidos   []PedidoEtiqueta `json:"-"`
}

// FalhaEtiqueta é um pedido que não entrou no arquivo. Repetir diz se vale tentar de novo (falha do canal) ou se é preciso resolver
// antes (nota pendente, envio cancelado).
type FalhaEtiqueta struct {
	PedidoID    uuid.UUID `json:"pedido_id"`
	ExtPedidoID string    `json:"ext_pedido_id"`
	Codigo      string    `json:"codigo" enum:"ja_impressa,sem_envio,cancelado,nao_liberada,canal,reconectar,sem_suporte"`
	Motivo      string    `json:"motivo"`
	Repetir     bool      `json:"repetir" doc:"É possível tentar novamente sem alterações"`
}

type GerarEtiquetasOut struct {
	Lotes  []LoteEtiqueta  `json:"lotes" doc:"Um arquivo por conta e por grupo de até 50 envios"`
	Falhas []FalhaEtiqueta `json:"falhas" doc:"Todos os pedidos não incluídos, de todas as contas"`
}

var brasilia = br.Local()

type pedidoEtq struct {
	id, conta, loja         uuid.UUID
	canal, ext, envio, stat string
	cancelado, impressa     *time.Time
}

// chaveEtiqueta é o SHA-256 (hex) de `conta|formato|reimp` e `|id` por pedido: a chave do arquivo guardado, que não pode mudar.
func chaveEtiqueta(conta uuid.UUID, formato string, reimp bool, ids []uuid.UUID) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s|%s|%t", conta, formato, reimp)
	for _, id := range ids {
		b.WriteString("|" + id.String())
	}
	return token.HashHexDe([]byte(b.String()))
}

// GerarEtiquetas busca no canal as etiquetas dos pedidos e guarda o arquivo para imprimir.
func (s *Service) GerarEtiquetas(ctx context.Context, in GerarEtiquetasIn) (GerarEtiquetasOut, error) {
	if err := perms.Require(ctx, PermPedidosEtiquetar); err != nil {
		return GerarEtiquetasOut{}, err
	}
	formato := in.Formato
	if formato == "" {
		formato = conector.EtiquetaPDF
	}
	if formato != conector.EtiquetaPDF && formato != conector.EtiquetaZPL {
		return GerarEtiquetasOut{}, apperr.Invalid(map[string]string{"formato": "Use pdf ou zpl."})
	}
	ids := slices.Compact(slices.SortedFunc(slices.Values(in.PedidoIDs), func(a, b uuid.UUID) int { return strings.Compare(a.String(), b.String()) }))
	if len(ids) == 0 {
		return GerarEtiquetasOut{}, apperr.Invalid(map[string]string{"pedido_ids": "Selecione ao menos um pedido."})
	}
	if len(ids) > maxPedidosEtiqueta {
		return GerarEtiquetasOut{}, apperr.Invalid(map[string]string{"pedido_ids": fmt.Sprintf("Até %d pedidos por vez.", maxPedidosEtiqueta)})
	}
	tenant := authctx.Atual(ctx).TenantID
	porConta := map[uuid.UUID][]pedidoEtq{}
	var ordem []uuid.UUID
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		for _, id := range ids {
			var p pedidoEtq
			err := tx.QueryRow(ctx, `SELECT m.id, m.conta_id, c.loja_id, c.canal, m.ext_pedido_id, m.ext_envio_id, m.status_canal, m.cancelado_em, m.etiqueta_impressa_em
				FROM mkt_pedidos m JOIN mkt_contas c ON c.id = m.conta_id WHERE m.id = $1`, id).Scan(&p.id, &p.conta, &p.loja, &p.canal, &p.ext, &p.envio, &p.stat, &p.cancelado, &p.impressa)
			if errors.Is(err, pgx.ErrNoRows) {
				return apperr.NotFound("Pedido do canal")
			}
			if err != nil {
				return err
			}
			if err := perms.RequireLoja(ctx, tx, p.loja); err != nil {
				return err
			}
			if _, ok := porConta[p.conta]; !ok {
				ordem = append(ordem, p.conta)
			}
			porConta[p.conta] = append(porConta[p.conta], p)
		}
		return nil
	})
	if err != nil {
		return GerarEtiquetasOut{}, err
	}
	out := GerarEtiquetasOut{Lotes: []LoteEtiqueta{}, Falhas: []FalhaEtiqueta{}}
	for _, conta := range ordem {
		grupo := porConta[conta]
		ref := ContaRef{ID: conta, LojaID: grupo[0].loja, Canal: grupo[0].canal}
		idsConta := make([]uuid.UUID, len(grupo))
		for i, p := range grupo {
			idsConta[i] = p.id
		}
		chave := chaveEtiqueta(conta, formato, in.Reimprimir, idsConta)
		// Pedido já impresso não pode sair de um arquivo repetido: sem o cache, o motivo «ja_impressa» é informado.
		usaCache := in.Reimprimir
		if !usaCache {
			usaCache = true
			for _, p := range grupo {
				if p.impressa != nil {
					usaCache = false
					break
				}
			}
		}
		// Trava por empresa e seleção: duas chamadas iguais ao mesmo tempo esperam uma pela outra, e a segunda acha o arquivo
		// da primeira no cache em vez de chamar o canal de novo. A transação só segura a trava (o trabalho usa outras conexões).
		// A fila em memória vem antes: quem espera a vez não segura conexão do banco, então um pool pequeno nunca fica sem
		// conexão para o trabalho de quem já tem a trava (com a trava só no banco, N chamadas iguais prendiam as N conexões).
		libera, err := s.travaEtiquetas.Travar(ctx, tenant.String()+"|"+chave)
		if err != nil {
			return out, err
		}
		err = s.db.Tx(ctx, func(lock pgx.Tx) error {
			if _, err := lock.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext(app_tenant()::text || $1))`, chave); err != nil {
				return err
			}
			if usaCache {
				if lotes, ok, err := s.lotesRecentes(ctx, chave); err != nil {
					return err
				} else if ok {
					for _, l := range lotes {
						out.Lotes = append(out.Lotes, l)
						out.Falhas = append(out.Falhas, l.Falhas...)
					}
					return nil
				}
			}
			lotes, falhas, err := s.gerarDaConta(ctx, tenant, ref, grupo, formato, in.Reimprimir, chave)
			out.Lotes = append(out.Lotes, lotes...)
			out.Falhas = append(out.Falhas, falhas...)
			return err
		})
		libera()
		if err != nil {
			return out, err
		}
	}
	// só o que o canal gerou agora: o arquivo repetido não é uma geração nova
	novas := map[uuid.UUID]int{}
	for _, l := range out.Lotes {
		if !l.Repetido {
			novas[l.ContaID] += l.Qtd
		}
	}
	if len(novas) > 0 {
		// os arquivos já foram gerados no canal: a falha do registro não os perde (TxRegistrando avisa a falha)
		_ = s.db.TxRegistrando(ctx, "canais: registrar etiquetas", func(tx pgx.Tx) error {
			for _, conta := range ordem {
				if novas[conta] == 0 {
					continue
				}
				if err := audit.Log(ctx, tx, "canal_conta", conta, "etiquetas_geradas", map[string]any{"quantidade": novas[conta], "formato": formato}); err != nil {
					return err
				}
			}
			return nil
		})
	}
	// Mesmo sem nenhum arquivo a resposta é 200 com a lista de falhas: o cliente mostra o motivo de cada pedido.
	return out, nil
}

// lotesRecentes devolve os arquivos já gerados para o mesmo pedido (mesma conta, pedidos, formato) nos últimos minutos.
func (s *Service) lotesRecentes(ctx context.Context, chave string) ([]LoteEtiqueta, bool, error) {
	var out []LoteEtiqueta
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, selectLoteEtiqueta+` WHERE l.chave = $1 AND l.criado_em > $2 AND l.expira_em > now() ORDER BY l.criado_em`, chave, s.agora().Add(-janelaRepeticao))
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			l, err := lerLote(rows)
			if err != nil {
				return err
			}
			l.Repetido = true
			out = append(out, l)
		}
		return rows.Err()
	})
	return out, len(out) > 0, err
}

const selectLoteEtiqueta = `SELECT l.id, l.conta_id, c.canal, l.formato, l.nome, l.qtd, l.pedidos, l.falhas, l.criado_em, l.expira_em FROM mkt_etiquetas_lotes l JOIN mkt_contas c ON c.id = l.conta_id`

func lerLote(r pgx.Row) (LoteEtiqueta, error) {
	var l LoteEtiqueta
	var ped, fal []byte
	if err := r.Scan(&l.ID, &l.ContaID, &l.Canal, &l.Formato, &l.Nome, &l.Qtd, &ped, &fal, &l.CriadoEm, &l.ExpiraEm); err != nil {
		return l, err
	}
	l.PedidoIDs, l.Falhas = []uuid.UUID{}, []FalhaEtiqueta{}
	_ = json.Unmarshal(ped, &l.PedidoIDs)
	_ = json.Unmarshal(fal, &l.Falhas)
	return l, nil
}

func etiquetador(s *Service, canal string) (conector.Etiquetador, error) {
	cn, ok := s.reg.Obter(canal)
	if !ok {
		return nil, &conector.ErrRegra{Codigo: "canal_indisponivel", Msg: "O canal não está disponível no Nitrous."}
	}
	e, ok := cn.(conector.Etiquetador)
	if !ok {
		return nil, conector.ErrNaoSuportado
	}
	return e, nil
}

// erroEtiqueta traduz o erro do canal em falha de um pedido. Devolve fatal quando a conta inteira ficou sem acesso.
func erroEtiqueta(p pedidoEtq, err error) (f FalhaEtiqueta, fatal bool) {
	f = FalhaEtiqueta{PedidoID: p.id, ExtPedidoID: p.ext, Codigo: "canal", Repetir: true}
	regra, ehRegra := conector.Regra(err)
	var aut *conector.ErrAutenticacao
	var lim *conector.ErrLimite
	switch {
	case ehRegra:
		f.Motivo, f.Repetir = regra.Msg, false
	case errors.As(err, &aut):
		f.Codigo, f.Motivo, f.Repetir, fatal = "reconectar", "A conta perdeu o acesso ao canal. Reconecte a conta.", false, true
	case errors.As(err, &lim):
		f.Motivo = "O canal limitou o número de chamadas. Tente novamente em instantes."
	case errors.Is(err, conector.ErrNaoSuportado):
		f.Codigo, f.Motivo, f.Repetir = "sem_suporte", "Este canal não oferece etiquetas pelo Nitrous.", false
	default:
		var ind *conector.ErrIndisponivel
		if errors.As(err, &ind) {
			f.Motivo = ind.Msg
		} else {
			f.Motivo = "Não foi possível comunicar com o canal agora. Tente novamente."
		}
	}
	return f, fatal
}

// gerarDaConta confere cada pedido no canal e gera os arquivos (um por grupo de até MaxEtiquetas envios).
func (s *Service) gerarDaConta(ctx context.Context, tenant uuid.UUID, conta ContaRef, grupo []pedidoEtq, formato string, reimp bool, chave string) ([]LoteEtiqueta, []FalhaEtiqueta, error) {
	var falhas []FalhaEtiqueta
	falhar := func(p pedidoEtq, codigo, motivo string, repetir bool) {
		falhas = append(falhas, FalhaEtiqueta{PedidoID: p.id, ExtPedidoID: p.ext, Codigo: codigo, Motivo: motivo, Repetir: repetir})
	}
	et, err := etiquetador(s, conta.Canal)
	if err != nil {
		for _, p := range grupo {
			f, _ := erroEtiqueta(p, err)
			falhas = append(falhas, f)
		}
		return nil, falhas, s.gravarFalhas(ctx, falhas)
	}
	var prontos []pedidoEtq
	abortou := false
	for _, p := range grupo {
		switch {
		case abortou:
			f, _ := erroEtiqueta(p, &conector.ErrAutenticacao{})
			falhas = append(falhas, f)
			continue
		case p.envio == "":
			falhar(p, "sem_envio", "O pedido não tem envio pelo canal; não há etiqueta.", false)
			continue
		case p.cancelado != nil || p.stat == "cancelado" || p.stat == "invalido":
			falhar(p, "cancelado", "O pedido foi cancelado.", false)
			continue
		case p.impressa != nil && !reimp:
			falhar(p, "ja_impressa", "A etiqueta já foi impressa. Marque «Reimprimir» para gerar novamente.", false)
			continue
		}
		var sit conector.SituacaoEtiqueta
		err := s.chamarCanal(ctx, tenant, conta, func(c context.Context, cn conector.Conector, cr conector.Credencial) error {
			var e error
			sit, e = et.SituacaoEtiqueta(c, cr, p.envio)
			return e
		})
		if err != nil {
			f, fatal := erroEtiqueta(p, err)
			falhas = append(falhas, f)
			if fatal {
				abortou = true
			}
			continue
		}
		if !sit.Pronta {
			falhar(p, "nao_liberada", sit.Motivo, false)
			continue
		}
		prontos = append(prontos, p)
	}
	var lotes []LoteEtiqueta
	max := et.MaxEtiquetas()
	if max < 1 {
		max = 1
	}
	for ini := 0; ini < len(prontos); ini += max {
		fim := min(ini+max, len(prontos))
		l, fs, err := s.arquivoDeEtiquetas(ctx, tenant, conta, et, prontos[ini:fim], formato, chave)
		falhas = append(falhas, fs...)
		if err != nil {
			return lotes, falhas, err
		}
		if l != nil {
			lotes = append(lotes, *l)
		}
	}
	// as falhas desta conta ficam guardadas nos arquivos (para o reenvio idêntico) e nos pedidos (para a lista)
	if len(lotes) > 0 {
		lotes[0].Falhas = falhas
		if err := s.gravarFalhasDoLote(ctx, lotes[0].ID, falhas); err != nil {
			return lotes, falhas, err
		}
	}
	return lotes, falhas, s.gravarFalhas(ctx, falhas)
}

// arquivoDeEtiquetas pede ao canal as etiquetas de um grupo. Se o canal recusa o grupo por regra, isola o envio culpado
// (uma chamada por envio) e refaz o arquivo só com os bons; falha de rede/limite deixa todos para repetir.
func (s *Service) arquivoDeEtiquetas(ctx context.Context, tenant uuid.UUID, conta ContaRef, et conector.Etiquetador, grupo []pedidoEtq, formato, chave string) (*LoteEtiqueta, []FalhaEtiqueta, error) {
	var falhas []FalhaEtiqueta
	buscar := func(g []pedidoEtq) (conector.Arquivo, error) {
		envios := make([]string, len(g))
		for i, p := range g {
			envios[i] = p.envio
		}
		var arq conector.Arquivo
		err := s.chamarCanal(ctx, tenant, conta, func(c context.Context, cn conector.Conector, cr conector.Credencial) error {
			var e error
			arq, e = et.Etiquetas(c, cr, envios, formato)
			return e
		})
		return arq, err
	}
	todasFalham := func(g []pedidoEtq, err error) {
		for _, p := range g {
			f, _ := erroEtiqueta(p, err)
			falhas = append(falhas, f)
		}
	}
	arq, err := buscar(grupo)
	if _, ok := conector.Regra(err); ok && len(grupo) > 1 {
		var bons []pedidoEtq
		for _, p := range grupo {
			if _, e := buscar([]pedidoEtq{p}); e != nil {
				f, _ := erroEtiqueta(p, e)
				falhas = append(falhas, f)
				continue
			}
			bons = append(bons, p)
		}
		if len(bons) == 0 {
			return nil, falhas, nil
		}
		grupo = bons
		if arq, err = buscar(grupo); err != nil {
			todasFalham(grupo, err)
			return nil, falhas, nil
		}
	} else if err != nil {
		todasFalham(grupo, err)
		return nil, falhas, nil
	}
	if len(arq.Dados) > maxArquivoEtiqueta {
		todasFalham(grupo, &conector.ErrIndisponivel{Msg: "O arquivo de etiquetas ficou grande demais. Gere com menos pedidos por vez."})
		return nil, falhas, nil
	}
	l, err := s.guardarLote(ctx, conta, grupo, arq, formato, chave)
	return l, falhas, err
}

func (s *Service) guardarLote(ctx context.Context, conta ContaRef, grupo []pedidoEtq, arq conector.Arquivo, formato, chave string) (*LoteEtiqueta, error) {
	ids := make([]uuid.UUID, len(grupo))
	for i, p := range grupo {
		ids[i] = p.id
	}
	agora := s.agora()
	nome := fmt.Sprintf("etiquetas-%s-%s.%s", conta.Canal, agora.In(brasilia).Format("20060102-150405"), formato)
	pedidos, _ := json.Marshal(ids)
	var l LoteEtiqueta
	var user *uuid.UUID
	if p, ok := authctx.From(ctx); ok && p.UserID != uuid.Nil {
		user = &p.UserID
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		id := uuid.Must(uuid.NewV7())
		if _, err := tx.Exec(ctx, `INSERT INTO mkt_etiquetas_lotes (id, tenant_id, conta_id, user_id, formato, nome, tipo, dados, qtd, pedidos, chave, criado_em, expira_em)
			VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)`, id, conta.ID, user, formato, nome, arq.Tipo, arq.Dados, len(ids), pedidos, chave, agora, agora.Add(validadeEtiqueta)); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE mkt_pedidos SET etiqueta_gerada_em = $2, etiqueta_erro = '', etiqueta_lote_id = $3, atualizado_em = now() WHERE id = ANY($1)`, ids, agora, id); err != nil {
			return err
		}
		if err := s.registrar(ctx, tx, conta.ID, "etiquetas", "info", "Etiquetas geradas para "+texto.Plural(len(ids), "pedido", "pedidos")+".", map[string]any{"lote": id.String(), "formato": formato}); err != nil {
			return err
		}
		var e error
		l, e = lerLote(tx.QueryRow(ctx, selectLoteEtiqueta+` WHERE l.id = $1`, id))
		return e
	})
	if err != nil {
		return nil, err
	}
	return &l, nil
}

func (s *Service) gravarFalhasDoLote(ctx context.Context, lote uuid.UUID, falhas []FalhaEtiqueta) error {
	b, _ := json.Marshal(falhas)
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE mkt_etiquetas_lotes SET falhas = $2 WHERE id = $1`, lote, b)
		return err
	})
}

// gravarFalhas guarda no pedido o motivo da última falha do canal (a lista mostra «erro» e o motivo). Quem já foi impresso (ja_impressa)
// não é um erro.
func (s *Service) gravarFalhas(ctx context.Context, falhas []FalhaEtiqueta) error {
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		for _, f := range falhas {
			if f.Codigo == "ja_impressa" {
				continue
			}
			if _, err := tx.Exec(ctx, `UPDATE mkt_pedidos SET etiqueta_erro = $2, atualizado_em = now() WHERE id = $1`, f.PedidoID, texto.Limitar(f.Motivo, 300)); err != nil {
				return err
			}
		}
		return nil
	})
}

// ---------- arquivo e impressão ----------

// ArquivoEtiqueta é o arquivo de um lote, para baixar e imprimir.
type ArquivoEtiqueta struct {
	Nome  string
	Tipo  string
	Dados []byte
}

// ObterArquivoEtiquetas devolve o arquivo de um lote (404 se de outra empresa/loja sem acesso; conflito se já passou dos 7 dias).
func (s *Service) ObterArquivoEtiquetas(ctx context.Context, id uuid.UUID) (ArquivoEtiqueta, error) {
	if err := perms.Require(ctx, PermPedidosEtiquetar); err != nil {
		return ArquivoEtiqueta{}, err
	}
	var a ArquivoEtiqueta
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var loja uuid.UUID
		var expira time.Time
		err := tx.QueryRow(ctx, `SELECT l.nome, l.tipo, l.dados, c.loja_id, l.expira_em FROM mkt_etiquetas_lotes l JOIN mkt_contas c ON c.id = l.conta_id WHERE l.id = $1`, id).Scan(&a.Nome, &a.Tipo, &a.Dados, &loja, &expira)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("Arquivo de etiquetas")
		}
		if err != nil {
			return err
		}
		if err := perms.RequireLoja(ctx, tx, loja); err != nil {
			return err
		}
		if !expira.After(s.agora()) {
			return apperr.Conflict("Este arquivo de etiquetas expirou. Gere novamente.")
		}
		return nil
	})
	return a, err
}

// MarcarEtiquetasImpressas marca como impressos os pedidos de um lote. Repetir não muda nada (a primeira data fica).
func (s *Service) MarcarEtiquetasImpressas(ctx context.Context, id uuid.UUID) (int, error) {
	if err := perms.Require(ctx, PermPedidosEtiquetar); err != nil {
		return 0, err
	}
	var n int
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var loja, conta uuid.UUID
		var ped []byte
		err := tx.QueryRow(ctx, `SELECT l.conta_id, c.loja_id, l.pedidos FROM mkt_etiquetas_lotes l JOIN mkt_contas c ON c.id = l.conta_id WHERE l.id = $1`, id).Scan(&conta, &loja, &ped)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("Arquivo de etiquetas")
		}
		if err != nil {
			return err
		}
		if err := perms.RequireLoja(ctx, tx, loja); err != nil {
			return err
		}
		var ids []uuid.UUID
		_ = json.Unmarshal(ped, &ids)
		// diz quantos pedidos ainda não estavam marcados: repetir não gera registro
		rows, err := tx.Query(ctx, `WITH antes AS (SELECT id, etiqueta_impressa_em IS NULL AS nova FROM mkt_pedidos WHERE id = ANY($1) AND conta_id = $2 FOR UPDATE)
			UPDATE mkt_pedidos m SET etiqueta_impressa_em = coalesce(m.etiqueta_impressa_em, now()), etiqueta_erro = '', atualizado_em = now()
			FROM antes WHERE m.id = antes.id RETURNING antes.nova`, ids, conta)
		if err != nil {
			return err
		}
		marcados, err := pgx.CollectRows(rows, pgx.RowTo[bool])
		if err != nil {
			return err
		}
		n = len(marcados)
		novas := 0
		for _, nova := range marcados {
			if nova {
				novas++
			}
		}
		if novas > 0 {
			if err := audit.Log(ctx, tx, "canal_conta", conta, "etiquetas_impressas", map[string]any{"quantidade": novas, "lote_id": id}); err != nil {
				return err
			}
		}
		return s.registrar(ctx, tx, conta, "etiquetas", "info", "Etiquetas marcadas como impressas: "+texto.Plural(n, "pedido", "pedidos")+".", map[string]any{"lote": id.String()})
	})
	return n, err
}
