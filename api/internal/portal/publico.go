package portal

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/financeiro"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/vendas"
)

// ---------- Lado do cliente (sem login: o link é a credencial) ----------

type PortalBoleto struct {
	ID             uuid.UUID `json:"id"`
	Descricao      string    `json:"descricao"`
	Parcela        int       `json:"parcela"`
	Parcelas       int       `json:"parcelas"`
	Vencimento     string    `json:"vencimento"`
	Valor          string    `json:"valor"`
	Vencido        bool      `json:"vencido"`
	BancoNome      string    `json:"banco_nome"`
	NossoNumero    string    `json:"nosso_numero"`
	LinhaDigitavel string    `json:"linha_digitavel"`
	PixCopiaECola  string    `json:"pix_copia_e_cola"`
}

type PortalNota struct {
	ID         uuid.UUID `json:"id"`
	Modelo     int       `json:"modelo" doc:"55 = NF-e, 65 = NFC-e"`
	Serie      int       `json:"serie"`
	Numero     int64     `json:"numero"`
	Emissao    time.Time `json:"emissao"`
	Total      string    `json:"total"`
	Status     string    `json:"status" enum:"autorizada,cancelada"`
	PodeBaixar bool      `json:"pode_baixar" doc:"Há XML para baixar"`
}

type PortalPedido struct {
	Etapa    string `json:"etapa" enum:"orcamento,venda"`
	Numero   int64  `json:"numero"`
	Data     string `json:"data"`
	Total    string `json:"total"`
	Situacao string `json:"situacao"`
	Token    string `json:"token" doc:"Abre o documento em /p/{token}, com o aceite que já existe"`
}

type PortalVale struct {
	Codigo       string  `json:"codigo"`
	Saldo        string  `json:"saldo"`
	ValorInicial string  `json:"valor_inicial"`
	Validade     *string `json:"validade" doc:"Último dia de uso (AAAA-MM-DD). Vazio = não vence"`
	Vencido      bool    `json:"vencido" doc:"Passou da validade: não paga compra até a loja prorrogar (o saldo continua)"`
}

type PortalVisao struct {
	Empresa  string         `json:"empresa"`
	Cliente  string         `json:"cliente"`
	ExpiraEm time.Time      `json:"expira_em"`
	Escopo   []string       `json:"escopo"`
	Boletos  []PortalBoleto `json:"boletos"`
	Notas    []PortalNota   `json:"notas"`
	Pedidos  []PortalPedido `json:"pedidos"`
	Vales    []PortalVale   `json:"vales"`
}

type linkResolvido struct {
	id, pessoa uuid.UUID
	escopo     []string
	expira     time.Time
}

// naoEncontrado é a única resposta para link errado, vencido, revogado ou de cliente que saiu: igual em tudo.
func naoEncontrado() error { return apperr.NotFound("Portal") }

// resolver acha a empresa e o cliente do link (e registra o acesso). Devolve um contexto de visitante dentro da empresa.
func (s *Service) resolver(ctx context.Context, tok string) (context.Context, linkResolvido, error) {
	tok = strings.TrimSpace(tok)
	if len(tok) < 16 || len(tok) > 64 {
		return ctx, linkResolvido{}, naoEncontrado()
	}
	var tenant uuid.UUID
	var l linkResolvido
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `SELECT o_tenant, o_id, o_pessoa, o_escopo, o_expira FROM app_link_portal($1)`, hashToken(tok)).Scan(&tenant, &l.id, &l.pessoa, &l.escopo, &l.expira)
		if errors.Is(err, pgx.ErrNoRows) {
			// dentro da transação: o SysTx traduziria para o 404 genérico («Registro»), diferente do link curto
			return naoEncontrado()
		}
		return err
	})
	if e, ok := apperr.As(err); ok && e.Kind == apperr.KindNotFound {
		return ctx, linkResolvido{}, err
	}
	if err != nil {
		// banco fora não é «link inexistente» (ROB-04)
		return ctx, linkResolvido{}, httpapi.IndisponivelSeInfra(ctx, "portal.resolver_link", err, httpapi.RetryIndisponivel)
	}
	return authctx.With(ctx, authctx.Principal{TenantID: tenant, Nome: "Cliente (portal)", Tipo: "cliente", Canal: "link"}), l, nil
}

// Visao é a tela inicial do portal: só o que é do cliente do link e só o que o escopo do link permite.
func (s *Service) Visao(ctx context.Context, tok string) (PortalVisao, error) {
	ctx, l, err := s.resolver(ctx, tok)
	if err != nil {
		return PortalVisao{}, err
	}
	out := PortalVisao{ExpiraEm: l.expira, Escopo: l.escopo, Boletos: []PortalBoleto{}, Notas: []PortalNota{}, Pedidos: []PortalPedido{}, Vales: []PortalVale{}}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT coalesce(nullif(p.razao_social, ''), p.nome), (SELECT nome FROM tenants) FROM pessoas p
			WHERE p.id = $1 AND p.deleted_at IS NULL AND p.ativo`, l.pessoa).Scan(&out.Cliente, &out.Empresa); err != nil {
			return naoEncontrado()
		}
		if slices.Contains(l.escopo, "boletos") {
			bs, err := financeiro.BoletosEmAbertoDoCliente(ctx, tx, l.pessoa)
			if err != nil {
				return err
			}
			hoje := s.agora().In(br.Fuso).Format(time.DateOnly)
			for _, b := range bs {
				out.Boletos = append(out.Boletos, PortalBoleto{ID: b.ID, Descricao: b.Descricao, Parcela: b.Parcela, Parcelas: b.Parcelas, Vencimento: b.Vencimento, Valor: b.Valor,
					Vencido: b.Vencimento < hoje, BancoNome: b.BancoNome, NossoNumero: b.NossoNumero, LinhaDigitavel: b.LinhaDigitavel, PixCopiaECola: b.PixCopiaECola})
			}
		}
		if slices.Contains(l.escopo, "notas") {
			rows, err := tx.Query(ctx, `SELECT id, modelo, serie, numero, emissao, total::text, status, coalesce(xml, '') <> ''
				FROM notas_fiscais WHERE destinatario_id = $1 AND deleted_at IS NULL AND tipo_operacao = 1 AND origem <> 'importada' AND status IN ('autorizada','cancelada')
				ORDER BY emissao DESC LIMIT 30`, l.pessoa)
			if err != nil {
				return err
			}
			for rows.Next() {
				var n PortalNota
				if err := rows.Scan(&n.ID, &n.Modelo, &n.Serie, &n.Numero, &n.Emissao, &n.Total, &n.Status, &n.PodeBaixar); err != nil {
					rows.Close()
					return err
				}
				out.Notas = append(out.Notas, n)
			}
			rows.Close()
			if err := rows.Err(); err != nil {
				return err
			}
		}
		if slices.Contains(l.escopo, "pedidos") {
			ps, err := vendas.PedidosCompartilhaveisDoCliente(ctx, tx, l.pessoa, 20)
			if err != nil {
				return err
			}
			for _, p := range ps {
				out.Pedidos = append(out.Pedidos, PortalPedido{Etapa: p.Etapa, Numero: p.Numero, Data: p.Data, Total: p.Total, Situacao: p.Situacao, Token: p.Token})
			}
		}
		if slices.Contains(l.escopo, "vales") {
			rows, err := tx.Query(ctx, `SELECT codigo, saldo::text, valor_inicial::text, validade FROM vales_compra WHERE cliente_id = $1 AND ativo AND saldo > 0 ORDER BY created_at DESC LIMIT 20`, l.pessoa)
			if err != nil {
				return err
			}
			for rows.Next() {
				var v PortalVale
				var validade *time.Time
				if err := rows.Scan(&v.Codigo, &v.Saldo, &v.ValorInicial, &validade); err != nil {
					rows.Close()
					return err
				}
				if validade != nil {
					d := validade.Format(br.LayoutData)
					v.Validade, v.Vencido = &d, vendas.ValeVencido(validade)
				}
				out.Vales = append(out.Vales, v)
			}
			rows.Close()
			return rows.Err()
		}
		return nil
	})
	return out, err
}

// Boleto devolve o boleto em aberto do cliente para imprimir (2ª via). O que a empresa guarda por dentro (plano de contas,
// centro de custo, competência, fantasia) sai em branco: o cliente não precisa disso.
func (s *Service) Boleto(ctx context.Context, tok string, id uuid.UUID) (financeiro.BoletoDetalhe, error) {
	ctx, l, err := s.resolver(ctx, tok)
	if err != nil {
		return financeiro.BoletoDetalhe{}, err
	}
	if !slices.Contains(l.escopo, "boletos") {
		return financeiro.BoletoDetalhe{}, naoEncontrado()
	}
	var out financeiro.BoletoDetalhe
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		out, err = financeiro.BoletoAbertoDoCliente(ctx, tx, l.pessoa, id)
		if err != nil {
			return naoEncontrado()
		}
		return nil
	})
	if err != nil {
		return financeiro.BoletoDetalhe{}, err
	}
	out.PlanoContaCodigo, out.PlanoContaNome, out.CentroCustoNome, out.Competencia = "", "", "", ""
	out.EntidadeFantasia, out.FormaNome, out.ContaBancariaNome, out.Motivo = "", "", "", ""
	return out, nil
}

// notaDoCliente acha a nota (e o token dela) se for do cliente do link e estiver emitida.
func (s *Service) notaDoCliente(ctx context.Context, tx pgx.Tx, pessoa, id uuid.UUID) (token, chave string, numero int64, err error) {
	err = tx.QueryRow(ctx, `SELECT token, coalesce(chave, ''), numero FROM notas_fiscais
		WHERE id = $1 AND destinatario_id = $2 AND deleted_at IS NULL AND tipo_operacao = 1 AND origem <> 'importada' AND status IN ('autorizada','cancelada')`, id, pessoa).Scan(&token, &chave, &numero)
	if err != nil {
		return "", "", 0, naoEncontrado()
	}
	return token, chave, numero, nil
}

type ArquivoPortal struct {
	Nome  string
	Tipo  string
	Dados []byte
}

// NotaXML baixa o XML da nota do cliente.
func (s *Service) NotaXML(ctx context.Context, tok string, id uuid.UUID) (ArquivoPortal, error) {
	ctx, l, err := s.resolver(ctx, tok)
	if err != nil {
		return ArquivoPortal{}, err
	}
	if !slices.Contains(l.escopo, "notas") {
		return ArquivoPortal{}, naoEncontrado()
	}
	var a ArquivoPortal
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		_, chave, numero, err := s.notaDoCliente(ctx, tx, l.pessoa, id)
		if err != nil {
			return err
		}
		var xml string
		if err := tx.QueryRow(ctx, `SELECT coalesce(xml, '') FROM notas_fiscais WHERE id = $1`, id).Scan(&xml); err != nil || xml == "" {
			return naoEncontrado()
		}
		nome := chave
		if nome == "" {
			nome = "nota-" + strconv.FormatInt(numero, 10)
		}
		a = ArquivoPortal{Nome: nome + "-nfe.xml", Tipo: "application/xml", Dados: []byte(xml)}
		return nil
	})
	return a, err
}

// NotaPDF baixa o DANFE da nota do cliente: o mesmo PDF do link público da nota (mesmos estados), pedido pelo token da nota.
func (s *Service) NotaPDF(ctx context.Context, tok string, id uuid.UUID) (ArquivoPortal, error) {
	if s.danfe == nil {
		return ArquivoPortal{}, naoEncontrado()
	}
	ctx, l, err := s.resolver(ctx, tok)
	if err != nil {
		return ArquivoPortal{}, err
	}
	if !slices.Contains(l.escopo, "notas") {
		return ArquivoPortal{}, naoEncontrado()
	}
	var tokNota string
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		tokNota, _, _, err = s.notaDoCliente(ctx, tx, l.pessoa, id)
		return err
	}); err != nil {
		return ArquivoPortal{}, err
	}
	arq, err := s.danfe.DanfePDFPorToken(ctx, tokNota)
	if err != nil {
		return ArquivoPortal{}, naoEncontrado()
	}
	return ArquivoPortal{Nome: arq.Nome, Tipo: "application/pdf", Dados: arq.Dados}, nil
}
