package cobranca

import (
	"context"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

// Encargos é a multa e os juros de atraso sugeridos para pagar a conta numa data. Quem baixa pode editar.
type Encargos struct {
	Aplicavel    bool   `json:"aplicavel" doc:"Conta a receber, de loja com multa e juros ativados"`
	Motivo       string `json:"motivo,omitempty" doc:"Por que não se aplica"`
	Vencimento   string `json:"vencimento"`
	Data         string `json:"data" doc:"Dia do pagamento considerado"`
	DiasAtraso   int    `json:"dias_atraso"`
	Base         string `json:"base" doc:"Valor sobre o qual se calcula"`
	MultaPct     string `json:"multa_pct"`
	JurosMesPct  string `json:"juros_mes_pct"`
	CarenciaDias int    `json:"carencia_dias"`
	Multa        string `json:"multa"`
	Juros        string `json:"juros"`
	Total        string `json:"total" doc:"Multa mais juros"`
	TetoAplicado bool   `json:"teto_aplicado" doc:"O teto de juros da loja limitou o valor"`
}

type contaCobranca struct {
	tipo       string
	origem     string
	loja       uuid.UUID
	numero     int64
	vencimento time.Time
	pessoa     *uuid.UUID
	saldo      decimal.Decimal
	cancelada  bool
}

func carregarConta(ctx context.Context, tx pgx.Tx, id uuid.UUID) (contaCobranca, error) {
	c, err := lerConta(ctx, tx, id)
	if err != nil {
		return c, err
	}
	return c, perms.RequireLoja(ctx, tx, c.loja)
}

// cobravel: só conta a receber de cliente entra em multa, juros e régua. O crédito que o fornecedor deve por uma devolução
// de compra (origem "devolucao_compra", OE-20) é conta a receber, mas não é cobrança de cliente.
func (c contaCobranca) cobravel() bool { return c.tipo == "receber" && c.origem != "devolucao_compra" }

// lerConta lê a conta sem conferir a loja do usuário (a régua roda como sistema, sem usuário).
func lerConta(ctx context.Context, tx pgx.Tx, id uuid.UUID) (contaCobranca, error) {
	var c contaCobranca
	var cancelado *time.Time
	err := tx.QueryRow(ctx, `SELECT tipo, origem, loja_id, numero, vencimento, pessoa_id, greatest(valor + juros - desconto - valor_pago, 0), cancelado_em
		FROM lancamentos WHERE id = $1 AND deleted_at IS NULL`, id).Scan(&c.tipo, &c.origem, &c.loja, &c.numero, &c.vencimento, &c.pessoa, &c.saldo, &cancelado)
	if err == pgx.ErrNoRows {
		return c, apperr.NotFound("Lançamento")
	}
	if err != nil {
		return c, err
	}
	c.cancelada = cancelado != nil
	return c, nil
}

func lerPolitica(ctx context.Context, tx pgx.Tx, loja uuid.UUID) (Politica, error) {
	p := Politica{TetoPct: decimal.NewFromInt(100)}
	err := tx.QueryRow(ctx, `SELECT encargos_ativo, multa_pct, juros_mes_pct, carencia_dias, juros_teto_pct, regua_ativa FROM cobranca_lojas WHERE loja_id = $1`, loja).
		Scan(&p.Ativa, &p.MultaPct, &p.JurosMesPct, &p.Carencia, &p.TetoPct, &p.Regua)
	if err == pgx.ErrNoRows {
		return Politica{TetoPct: decimal.NewFromInt(100)}, nil
	}
	return p, err
}

// encargosDe calcula os encargos de uma conta já carregada, sobre "base" (vazio: o saldo).
func encargosDe(c contaCobranca, p Politica, data time.Time, base decimal.Decimal) Encargos {
	if base.Sign() <= 0 {
		base = c.saldo
	}
	out := Encargos{Vencimento: c.vencimento.Format(time.DateOnly), Data: data.Format(time.DateOnly), Base: num.S2(base),
		MultaPct: num.S2(p.MultaPct), JurosMesPct: num.S2(p.JurosMesPct), CarenciaDias: p.Carencia,
		Multa: "0.00", Juros: "0.00", Total: "0.00"}
	r := Calcular(base, c.vencimento, data, p)
	out.DiasAtraso = r.DiasAtraso
	switch {
	case !c.cobravel():
		out.Motivo = "Só conta a receber de cliente tem multa e juros de atraso."
		return out
	case c.cancelada || c.saldo.Sign() <= 0:
		out.Motivo = "A conta não tem saldo em aberto."
		return out
	case !p.Ativa:
		out.Motivo = "A loja não ativou multa e juros de atraso."
		return out
	}
	out.Aplicavel = true
	out.Multa, out.Juros, out.Total, out.TetoAplicado = num.S2(r.Multa), num.S2(r.Juros), num.S2(r.Total()), r.Teto
	return out
}

// Encargos sugere a multa e os juros de pagar a conta na data (vazio: hoje, em Brasília) o valor informado (vazio: o saldo).
// Serve ao diálogo de baixa e ao MCP; quem baixa pode editar, e o que foi cobrado fica na baixa do lançamento.
func (s *Service) Encargos(ctx context.Context, id uuid.UUID, data, valor string) (Encargos, error) {
	var out Encargos
	if err := perms.Require(ctx, permVer); err != nil {
		return out, err
	}
	f := apperr.Fields{}
	dia := s.hoje()
	if strings.TrimSpace(data) != "" {
		if d := num.Data(f, "data", data, false); d != nil {
			dia = *d
		}
	}
	var base decimal.Decimal
	if strings.TrimSpace(valor) != "" {
		base = num.Moeda(f, "valor", valor)
	}
	if err := f.Err(); err != nil {
		return out, err
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		c, err := carregarConta(ctx, tx, id)
		if err != nil {
			return err
		}
		p, err := lerPolitica(ctx, tx, c.loja)
		if err != nil {
			return err
		}
		out = encargosDe(c, p, dia, base)
		return nil
	})
	return out, err
}

// Envio é uma linha do histórico de cobrança da conta.
type Envio struct {
	ID           uuid.UUID `json:"id"`
	Canal        string    `json:"canal" enum:"email,whatsapp_manual,manual"`
	Status       string    `json:"status" enum:"enviado,ignorado"`
	PassoDias    *int      `json:"passo_dias,omitempty"`
	Motivo       string    `json:"motivo,omitempty" doc:"Para «ignorado», o motivo do não envio; para contato manual, a observação"`
	Destinatario string    `json:"destinatario,omitempty" sensivel:"contato"`
	Assunto      string    `json:"assunto,omitempty"`
	Ator         string    `json:"ator,omitempty"`
	CriadoEm     time.Time `json:"criado_em"`
}

// CobrancaConta é o quadro de cobrança de uma conta a receber.
type CobrancaConta struct {
	AtualizadoEm     time.Time  `json:"atualizado_em" doc:"Versão da opção de saída do cliente da cobrança"`
	Encargos         Encargos   `json:"encargos" doc:"Se pagasse hoje"`
	ReguaAtiva       bool       `json:"regua_ativa"`
	ClienteID        *uuid.UUID `json:"cliente_id,omitempty"`
	ClienteNome      string     `json:"cliente_nome,omitempty"`
	TemEmail         bool       `json:"tem_email"`
	SaiuDaCobranca   bool       `json:"saiu_da_cobranca" doc:"O cliente pediu para não receber cobrança automática"`
	MotivoSaida      string     `json:"motivo_saida,omitempty"`
	MensagemSugerida string     `json:"mensagem_sugerida" doc:"Texto do passo que vale para o atraso de hoje"`
	WhatsAppLink     string     `json:"whatsapp_link,omitempty" doc:"wa.me com a mensagem pronta (envio manual: a automação espera a V-04)" sensivel:"contato"`
	Historico        []Envio    `json:"historico"`
}

type pessoaCobranca struct {
	saidaAtualizadaEm time.Time
	nome, email, fone string
	saiu              bool
	motivo            string
	inativa, excluida bool
}

func lerPessoa(ctx context.Context, tx pgx.Tx, id uuid.UUID) (pessoaCobranca, error) {
	var p pessoaCobranca
	err := tx.QueryRow(ctx, `
		SELECT coalesce(nullif(p.razao_social, ''), p.nome), coalesce(p.email, ''), `+br.SQLCelularOuTelefone("p.celular", "p.telefone")+`,
		       o.pessoa_id IS NOT NULL, coalesce(o.motivo, ''), NOT p.ativo, p.deleted_at IS NOT NULL, p.cobranca_saida_atualizado_em
		FROM pessoas p LEFT JOIN cobranca_optout o ON o.pessoa_id = p.id WHERE p.id = $1`, id).Scan(&p.nome, &p.email, &p.fone, &p.saiu, &p.motivo, &p.inativa, &p.excluida, &p.saidaAtualizadaEm)
	return p, err
}

// passoDe escolhe o passo ativo mais alto já alcançado pelo atraso; sem nenhum alcançado, o primeiro.
func passoDe(passos []Passo, atraso int) (Passo, bool) {
	var achado *Passo
	for i := range passos {
		if passos[i].Ativo && passos[i].Dias <= atraso && (achado == nil || passos[i].Dias > achado.Dias) {
			achado = &passos[i]
		}
	}
	if achado == nil {
		return Passo{}, false
	}
	return *achado, true
}

func lerPassos(ctx context.Context, tx pgx.Tx) ([]Passo, error) {
	rows, err := tx.Query(ctx, `SELECT dias, assunto, mensagem, ativo FROM cobranca_passos ORDER BY dias`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Passo])
}

// Conta mostra a situação de cobrança de uma conta a receber: encargos de hoje, histórico, saída da cobrança, o texto
// e o link do WhatsApp para contato manual.
func (s *Service) Conta(ctx context.Context, id uuid.UUID) (CobrancaConta, error) {
	out := CobrancaConta{Historico: []Envio{}}
	if err := perms.Require(ctx, permVer); err != nil {
		return out, err
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		c, err := carregarConta(ctx, tx, id)
		if err != nil {
			return err
		}
		p, err := lerPolitica(ctx, tx, c.loja)
		if err != nil {
			return err
		}
		hoje := s.hoje()
		var fone string
		out.Encargos = encargosDe(c, p, hoje, decimal.Zero)
		out.ReguaAtiva = p.Regua
		loja, achou, err := db.NomeDe(ctx, tx, "lojas", c.loja)
		if err == nil && !achou {
			err = pgx.ErrNoRows
		}
		if err != nil {
			return err
		}
		d := DadosMensagem{Cliente: "cliente", Loja: loja, Numero: strconv.FormatInt(c.numero, 10), Vencimento: c.vencimento.Format(time.DateOnly), Valor: c.saldo,
			Multa: decimal.RequireFromString(out.Encargos.Multa), Juros: decimal.RequireFromString(out.Encargos.Juros), Atraso: out.Encargos.DiasAtraso}
		if c.pessoa != nil {
			pe, err := lerPessoa(ctx, tx, *c.pessoa)
			if err != nil && err != pgx.ErrNoRows {
				return err
			}
			out.AtualizadoEm = pe.saidaAtualizadaEm
			out.ClienteID, out.ClienteNome, out.TemEmail, out.SaiuDaCobranca, out.MotivoSaida = c.pessoa, pe.nome, pe.email != "", pe.saiu, pe.motivo
			d.Cliente, fone = pe.nome, pe.fone
		}
		passos, err := lerPassos(ctx, tx)
		if err != nil {
			return err
		}
		if len(passos) == 0 {
			passos = Sugestao()
		}
		texto := passos[min(1, len(passos)-1)].Mensagem
		if pa, ok := passoDe(passos, -c.diasAteVencer(hoje)); ok {
			texto = pa.Mensagem
		}
		out.MensagemSugerida = d.Montar(texto)
		out.WhatsAppLink = LinkWhatsApp(fone, out.MensagemSugerida)
		rows, err := tx.Query(ctx, `SELECT id, canal, status, passo_dias, motivo, destinatario, assunto, ator_nome, criado_em
			FROM cobranca_envios WHERE lancamento_id = $1 ORDER BY criado_em DESC, id DESC`, id)
		if err != nil {
			return err
		}
		out.Historico, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Envio, error) {
			var e Envio
			err := r.Scan(&e.ID, &e.Canal, &e.Status, &e.PassoDias, &e.Motivo, &e.Destinatario, &e.Assunto, &e.Ator, &e.CriadoEm)
			return e, err
		})
		return err
	})
	return out, err
}

// diasAteVencer: dias de calendário até o vencimento (negativo: já venceu). O atraso dos passos é relativo ao vencimento,
// então um passo -3 vale a partir de três dias antes.
func (c contaCobranca) diasAteVencer(hoje time.Time) int {
	return int(br.DiaCivil(c.vencimento).Sub(br.DiaCivil(hoje)).Hours() / 24)
}

// maxTextoCobranca é o teto, em caracteres, do motivo da saída da cobrança e da observação do contato (a tag `maxLength:"300"`).
const maxTextoCobranca = 300

// passaDeCaracteres diz se s passa de max caracteres (runas, como o `maxLength` do schema: um «ã» vale um, não dois bytes; ROB-118).
func passaDeCaracteres(s string, max int) bool { return utf8.RuneCountInString(s) > max }

// SairDaCobranca liga ou desliga a saída do cliente da cobrança automática (a régua não envia mais e-mail a ele).
func (s *Service) SairDaCobranca(ctx context.Context, pessoa uuid.UUID, sair bool, motivo string, versao *time.Time) error {
	if err := perms.Require(ctx, permEditar); err != nil {
		return err
	}
	motivo = strings.TrimSpace(motivo)
	if passaDeCaracteres(motivo, maxTextoCobranca) {
		return apperr.InvalidMsg("O motivo tem no máximo 300 caracteres.")
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		var atual time.Time
		err := tx.QueryRow(ctx, `SELECT cobranca_saida_atualizado_em FROM pessoas WHERE id = $1 AND deleted_at IS NULL FOR NO KEY UPDATE`, pessoa).Scan(&atual)
		if err == pgx.ErrNoRows {
			return apperr.NotFound("Cliente")
		}
		if err != nil {
			return err
		}
		if err := edicao.Conferir(versao, atual); err != nil {
			return err
		}
		if sair {
			if _, err := tx.Exec(ctx, `INSERT INTO cobranca_optout (tenant_id, pessoa_id, motivo, por) VALUES (app_tenant(), $1, $2, $3)
				ON CONFLICT (tenant_id, pessoa_id) DO UPDATE SET motivo = $2, por = $3, desde = now()`, pessoa, motivo, authctx.Atual(ctx).Nome); err != nil {
				return err
			}
		} else if _, err := tx.Exec(ctx, `DELETE FROM cobranca_optout WHERE pessoa_id = $1`, pessoa); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE pessoas SET cobranca_saida_atualizado_em = greatest(clock_timestamp(), cobranca_saida_atualizado_em + interval '1 microsecond') WHERE id = $1`, pessoa); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "cobranca_cliente", pessoa, map[bool]string{true: "saiu", false: "voltou"}[sair], map[string]any{"motivo": motivo})
	})
}

// EntradaContato é o corpo de POST /financeiro/cobranca/contas/{id}/contatos.
type EntradaContato struct {
	Canal      string `json:"canal" enum:"whatsapp_manual,manual" doc:"whatsapp_manual: abriu o link do WhatsApp; manual: ligou, visitou…"`
	Observacao string `json:"observacao,omitempty" required:"false" maxLength:"300"`
}

// RegistrarContato anota na conta um contato de cobrança feito por uma pessoa.
func (s *Service) RegistrarContato(ctx context.Context, id uuid.UUID, in EntradaContato) (Envio, error) {
	var out Envio
	if err := perms.Require(ctx, permEditar+"|"+permCobrar); err != nil {
		return out, err
	}
	if in.Canal != "whatsapp_manual" && in.Canal != "manual" {
		return out, apperr.InvalidMsg("Canal desconhecido.")
	}
	obs := strings.TrimSpace(in.Observacao)
	if passaDeCaracteres(obs, maxTextoCobranca) {
		return out, apperr.InvalidMsg("A observação tem no máximo 300 caracteres.")
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		defer func() {
			if err == nil {
				// ID próprio, fora do histórico do lançamento: app_aprovacao_elegivel tira do aprovador quem tem linha no audit_log do alvo
				err = audit.Log(ctx, tx, "cobranca_contato", out.ID, "registrado", map[string]any{"lancamento_id": id, "canal": in.Canal})
			}
		}()
		c, err := carregarConta(ctx, tx, id)
		if err != nil {
			return err
		}
		if !c.cobravel() {
			return apperr.Conflict("Só conta a receber de cliente tem cobrança.")
		}
		out = Envio{ID: uuid.Must(uuid.NewV7()), Canal: in.Canal, Status: "enviado", Motivo: obs, Ator: authctx.Atual(ctx).Nome}
		return tx.QueryRow(ctx, `INSERT INTO cobranca_envios (id, tenant_id, lancamento_id, loja_id, pessoa_id, vencimento, canal, status, motivo, ator_nome)
			VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, 'enviado', $7, $8) RETURNING criado_em`,
			out.ID, id, c.loja, c.pessoa, c.vencimento, in.Canal, obs, out.Ator).Scan(&out.CriadoEm)
	})
	return out, err
}
