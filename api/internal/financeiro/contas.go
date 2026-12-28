package financeiro

import (
	"context"
	"fmt"
	bancoapi "nitrous/api/internal/bancos/api"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/texto"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/pix"
)

type ContaBancaria struct {
	ID                 uuid.UUID   `json:"id"`
	Nome               string      `json:"nome"`
	Banco              string      `json:"banco"`
	Agencia            string      `json:"agencia" sensivel:"bancario"`
	Conta              string      `json:"conta" sensivel:"bancario"`
	Modalidade         string      `json:"modalidade" enum:"pj,pf"`
	CodigoContabil     string      `json:"codigo_contabil"`
	Integracao         string      `json:"integracao" enum:"ofx,open_finance,nenhuma"`
	PixTipo            string      `json:"pix_tipo" enum:"cpf,cnpj,email,telefone,aleatoria,"`
	PixChave           string      `json:"pix_chave" doc:"Chave Pix da conta (QR estático nos recebimentos). É retornada vazia para usuários sem financeiro.auxiliares.ver: use pix_chave_mascarada. Ao salvar, esse usuário envia vazio para manter a chave salva" sensivel:"bancario"`
	PixChaveMascarada  string      `json:"pix_chave_mascarada" readOnly:"true" doc:"A chave com o miolo escondido, segura para exibir a qualquer usuário"`
	PixChaveDefinida   bool        `json:"pix_chave_definida" readOnly:"true" doc:"A conta tem chave Pix e gera QR"`
	RegraCPFCNPJ       bool        `json:"regra_cpf_cnpj" doc:"Conciliação: mesmo valor e mesmo CPF/CNPJ"`
	RegraExata         bool        `json:"regra_exata" doc:"Conciliação: mesmo valor e mesma data de vencimento"`
	RegraAproximada    bool        `json:"regra_aproximada" doc:"Conciliação: mesmo valor e vencimento com tolerância de ±5 dias"`
	RegraDescricao     bool        `json:"regra_descricao" doc:"Conciliação: mesmo valor e descrição parecida (≥ 80%)"`
	SaldoInicial       string      `json:"saldo_inicial"`
	Saldo              string      `json:"saldo" readOnly:"true" doc:"Saldo inicial + baixas (recebimentos entram, pagamentos saem)"`
	Ativo              bool        `json:"ativo"`
	UltimaAtualizacao  *time.Time  `json:"ultima_atualizacao"`
	UltimaMovimentacao *time.Time  `json:"ultima_movimentacao" readOnly:"true"`
	LojaIDs            []uuid.UUID `json:"loja_ids"`
	AtualizadoEm       time.Time   `json:"atualizado_em"`
}

type ContaBancariaInput struct {
	edicao.Precondicao
	Nome            string      `json:"nome" minLength:"1" maxLength:"80" jsonschema:"nome da conta (até 80 caracteres)"`
	Banco           string      `json:"banco,omitempty" required:"false" maxLength:"80" jsonschema:"nome ou código do banco"`
	Agencia         string      `json:"agencia,omitempty" required:"false" maxLength:"20" sensivel:"bancario" jsonschema:"número da agência"`
	Conta           string      `json:"conta,omitempty" required:"false" maxLength:"30" sensivel:"bancario" jsonschema:"número da conta, com dígito"`
	Modalidade      string      `json:"modalidade,omitempty" required:"false" enum:"pj,pf," jsonschema:"Valores: pj (pessoa jurídica), pf (pessoa física); vazio: não informada"`
	CodigoContabil  string      `json:"codigo_contabil,omitempty" required:"false" maxLength:"30" jsonschema:"código da conta no plano contábil"`
	Integracao      string      `json:"integracao,omitempty" required:"false" enum:"ofx,open_finance,nenhuma," jsonschema:"Integração para conciliar extratos. Valores: ofx, open_finance, nenhuma; vazio: nenhuma"`
	PixTipo         string      `json:"pix_tipo,omitempty" required:"false" enum:"cpf,cnpj,email,telefone,aleatoria," jsonschema:"Tipo da chave Pix. Valores: cpf, cnpj, email, telefone, aleatoria; vazio: sem chave"`
	PixChave        string      `json:"pix_chave,omitempty" required:"false" maxLength:"140" sensivel:"bancario" doc:"Enviada vazia por usuário sem financeiro.auxiliares.ver, mantém a chave salva"`
	RegraCPFCNPJ    *bool       `json:"regra_cpf_cnpj,omitempty" required:"false" jsonschema:"conciliação: casar a transação pelo CPF/CNPJ (true ativa)"`
	RegraExata      *bool       `json:"regra_exata,omitempty" required:"false" jsonschema:"conciliação: casar pelo valor exato (true ativa)"`
	RegraAproximada *bool       `json:"regra_aproximada,omitempty" required:"false" jsonschema:"conciliação: casar por valor aproximado (true ativa)"`
	RegraDescricao  *bool       `json:"regra_descricao,omitempty" required:"false" jsonschema:"conciliação: casar pela descrição (true ativa)"`
	SaldoInicial    string      `json:"saldo_inicial,omitempty" required:"false" jsonschema:"saldo inicial da conta em reais, texto decimal (vírgula também é aceita; no máximo 2 casas)"`
	Ativo           *bool       `json:"ativo,omitempty" required:"false" jsonschema:"false desativa a conta; vazio: ativa"`
	LojaIDs         []uuid.UUID `json:"loja_ids,omitempty" maxItems:"200" required:"false" doc:"Lojas onde a conta fica disponível. Vazio: todas."`
}

type ContasBancarias struct {
	Items                 []ContaBancaria `json:"items"`
	SaldoTotal            string          `json:"saldo_total" doc:"Soma dos saldos das contas ativas"`
	Ativas                int             `json:"ativas"`
	Integradas            int             `json:"integradas" doc:"Contas com Open Finance"`
	ConciliacoesPendentes int             `json:"conciliacoes_pendentes" doc:"Extratos importados (OFX) que ainda têm linhas pendentes"`
}

// efeito de uma baixa no saldo da conta: recebimentos entram, pagamentos saem; a tarifa sempre sai.
// A baixa «sem caixa» (abatimento de adiantamento, FIN-10) quita a conta sem mover dinheiro: efeito zero.
const efeitoBaixaSQL = `CASE WHEN b.sem_caixa THEN 0 WHEN l.tipo = 'receber' THEN b.valor + b.juros + b.multa - b.desconto - b.tarifa ELSE -(b.valor + b.juros + b.multa - b.desconto + b.tarifa) END`

// D-10: com os resumos ativos da empresa (resumo_ativo(), migration 1533), o saldo é saldo_inicial + o movimento materializado em
// saldo_conta (gatilhos em lancamento_baixas e lancamentos, mesma transação; migration 1532). Desligado (o padrão), soma todas as
// baixas da conta a cada leitura, como antes. O CASE só executa o ramo escolhido.
const contaCols = `c.id, c.nome, c.banco, c.agencia, c.conta, c.modalidade, c.codigo_contabil, c.integracao, coalesce(c.pix_tipo,''), c.pix_chave,
	c.regra_cpf_cnpj, c.regra_exata, c.regra_aproximada, c.regra_descricao, c.saldo_inicial,
	c.saldo_inicial + coalesce(CASE WHEN ` + db.ResumoAtivoSQL + ` THEN (SELECT sc.movimento FROM saldo_conta sc WHERE sc.conta_id = c.id)
		ELSE (SELECT sum(` + efeitoBaixaSQL + `) FROM lancamento_baixas b JOIN lancamentos l ON l.id = b.lancamento_id
			WHERE b.conta_id = c.id AND b.estornada_em IS NULL AND l.deleted_at IS NULL AND l.cancelado_em IS NULL) END, 0),
	c.ativo, c.ultima_atualizacao,
	CASE WHEN ` + db.ResumoAtivoSQL + ` THEN (SELECT sc.ultima_baixa FROM saldo_conta sc WHERE sc.conta_id = c.id)
		ELSE (SELECT max(b.created_at) FROM lancamento_baixas b WHERE b.conta_id = c.id AND b.estornada_em IS NULL) END,
	coalesce((SELECT array_agg(loja_id) FROM conta_bancaria_lojas WHERE conta_id = c.id), '{}'), c.updated_at`

func lerConta(r pgx.CollectableRow) (ContaBancaria, error) {
	var c ContaBancaria
	var ini, saldo decimal.Decimal
	err := r.Scan(&c.ID, &c.Nome, &c.Banco, &c.Agencia, &c.Conta, &c.Modalidade, &c.CodigoContabil, &c.Integracao, &c.PixTipo, &c.PixChave,
		&c.RegraCPFCNPJ, &c.RegraExata, &c.RegraAproximada, &c.RegraDescricao, &ini, &saldo, &c.Ativo, &c.UltimaAtualizacao, &c.UltimaMovimentacao, &c.LojaIDs, &c.AtualizadoEm)
	c.SaldoInicial, c.Saldo = num.S2(ini), num.S2(saldo)
	if c.LojaIDs == nil {
		c.LojaIDs = []uuid.UUID{}
	}
	return c, err
}

// permVerChavePix é quem vê (e pode apagar) a chave Pix inteira das contas.
const permVerChavePix = "financeiro.auxiliares.ver"

// ocultaPix preenche a chave mascarada e só deixa a chave inteira para quem enxerga as opções auxiliares do Financeiro.
func ocultaPix(ctx context.Context, c *ContaBancaria) {
	c.PixChaveDefinida = c.PixChave != ""
	c.PixChaveMascarada = pix.MascararChave(c.PixTipo, c.PixChave)
	if !perms.Has(ctx, permVerChavePix) {
		c.PixChave = ""
	}
}

func (s *Service) ListarContasBancarias(ctx context.Context, lojaID string) (ContasBancarias, error) {
	out := ContasBancarias{Items: []ContaBancaria{}, SaldoTotal: "0.00"}
	if err := podeVerAux(ctx); err != nil {
		return out, err
	}
	f := apperr.Fields{}
	loja, temLoja := db.IDFiltro(f, "loja_id", lojaID, db.TodasAsLojas)
	if err := f.Err(); err != nil {
		return out, err
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		q := `SELECT ` + contaCols + ` FROM contas_bancarias c`
		ps := &db.Condicoes{}
		if temLoja { // só as contas disponíveis nesta loja
			if err := perms.RequireLoja(ctx, tx, loja); err != nil {
				return err
			}
			q += ` WHERE EXISTS (SELECT 1 FROM conta_bancaria_lojas x WHERE x.conta_id = c.id AND x.loja_id = $1)`
			ps.ComArgs(loja) // o $1 literal acima
		}
		// quem tem acesso a só algumas lojas vê as contas disponíveis em alguma delas
		restrito, _, err := perms.Restrito(ctx, tx)
		if err != nil {
			return err
		}
		if restrito != nil {
			cond := fmt.Sprintf(`EXISTS (SELECT 1 FROM conta_bancaria_lojas y WHERE y.conta_id = c.id AND y.loja_id = ANY(%s))`, ps.Param(restrito))
			if len(ps.Args) == 1 {
				q += ` WHERE ` + cond
			} else {
				q += ` AND ` + cond
			}
		}
		// x:ok sql: where/cond montado só com fragmentos literais e placeholders $n (valores em args)
		rows, err := tx.Query(ctx, q+` ORDER BY c.ativo DESC, c.nome`, ps.Args...)
		if err != nil {
			return err
		}
		out.Items, err = pgx.CollectRows(rows, lerConta)
		if err != nil {
			return err
		}
		for i := range out.Items {
			ocultaPix(ctx, &out.Items[i])
		}
		total := decimal.Zero
		for _, c := range out.Items {
			if c.Ativo {
				out.Ativas++
				total = total.Add(decimal.RequireFromString(c.Saldo))
				if c.Integracao == "open_finance" {
					out.Integradas++
				}
			}
		}
		out.SaldoTotal = num.S2(total)
		return tx.QueryRow(ctx, `SELECT count(DISTINCT l.extrato_id) FROM extrato_linhas l JOIN extratos e ON e.id = l.extrato_id
			WHERE l.situacao = 'pendente' AND ($1::uuid[] IS NULL OR e.loja_id = ANY($1))`, restrito).Scan(&out.ConciliacoesPendentes)
	})
	return out, err
}

func obterConta(ctx context.Context, tx pgx.Tx, id uuid.UUID) (ContaBancaria, error) {
	rows, err := tx.Query(ctx, `SELECT `+contaCols+` FROM contas_bancarias c WHERE c.id = $1`, id)
	if err != nil {
		return ContaBancaria{}, err
	}
	c, err := pgx.CollectExactlyOneRow(rows, lerConta)
	if err == pgx.ErrNoRows {
		return c, apperr.NotFound("Conta bancária")
	}
	if err != nil {
		return c, err
	}
	// quem tem acesso a só algumas lojas só alcança as contas disponíveis em alguma delas
	permitidas, restrito, err := perms.Restrito(ctx, tx)
	if err != nil {
		return c, err
	}
	if restrito && !slices.ContainsFunc(c.LojaIDs, func(l uuid.UUID) bool { return slices.Contains(permitidas, l) }) {
		return c, apperr.Forbidden("Você não tem acesso a esta conta (ela só está disponível em lojas a que você não tem acesso).")
	}
	return c, nil
}

func (s *Service) ObterContaBancaria(ctx context.Context, id uuid.UUID) (ContaBancaria, error) {
	if err := podeVerAux(ctx); err != nil {
		return ContaBancaria{}, err
	}
	var out ContaBancaria
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		out, err = obterConta(ctx, tx, id)
		ocultaPix(ctx, &out)
		return err
	})
	return out, err
}

// validarPix confere a chave contra o tipo e a devolve normalizada (CPF/CNPJ só com dígitos, telefone +55..., EVP em minúsculas).
func validarPix(f apperr.Fields, tipo, chave string) string {
	if chave == "" {
		return ""
	}
	if tipo == "" {
		f.Add("pix_tipo", "Escolha o tipo da chave Pix.")
		return chave
	}
	n, ok := pix.NormalizarChave(tipo, chave)
	if !ok {
		f.Add("pix_chave", "Chave Pix inválida para o tipo escolhido.")
		return chave
	}
	return n
}

func (s *Service) SalvarContaBancaria(ctx context.Context, id uuid.UUID, in ContaBancariaInput) (ContaBancaria, error) {
	if err := perms.Require(ctx, perms.CriarOuEditar("financeiro.auxiliares", id)); err != nil {
		return ContaBancaria{}, err
	}
	// PERM-17: o que a pessoa não vê não se apaga nem vira máscara (antes de validar a chave Pix)
	var gravada *ContaBancaria
	if id != uuid.Nil && len(authctx.Atual(ctx).Campos) > 0 {
		if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
			c, err := obterConta(ctx, tx, id)
			gravada = &c
			return err
		}); err != nil {
			return ContaBancaria{}, err
		}
	}
	if err := acesso.Preservar(ctx, &in, gravada); err != nil {
		return ContaBancaria{}, err
	}
	f := apperr.Fields{}
	if !texto.CabeLista(f, "loja_ids", len(in.LojaIDs), texto.MaxLojas, "A lista de lojas") {
		return ContaBancaria{}, f.Err()
	}
	in.Nome = strings.TrimSpace(in.Nome)
	if in.Nome == "" {
		f.Add("nome", "Informe o nome da conta.")
	}
	if in.Modalidade == "" {
		in.Modalidade = "pj"
	}
	if in.Integracao == "" {
		in.Integracao = "ofx"
	}
	b := func(p *bool, padrao bool) bool {
		if p == nil {
			return padrao
		}
		return *p
	}
	saldo := num.Moeda(f, "saldo_inicial", in.SaldoInicial)
	if in.PixTipo != pix.TipoCNPJ {
		in.PixChave = strings.TrimSpace(in.PixChave)
	}
	in.PixChave = validarPix(f, in.PixTipo, in.PixChave)
	if err := f.Err(); err != nil {
		return ContaBancaria{}, err
	}
	var out ContaBancaria
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		permitidas, restrito, err := perms.Restrito(ctx, tx)
		if err != nil {
			return err
		}
		if len(in.LojaIDs) == 0 { // todas as lojas (as do usuário, se ele tem acesso a só algumas)
			if restrito {
				in.LojaIDs = permitidas
			} else {
				rows, err := tx.Query(ctx, `SELECT id FROM lojas`)
				if err != nil {
					return err
				}
				if in.LojaIDs, err = pgx.CollectRows(rows, pgx.RowTo[uuid.UUID]); err != nil {
					return err
				}
			}
		}
		if err := confere(ctx, tx, f, "loja_ids", "lojas", in.LojaIDs...); err != nil {
			return err
		}
		if err := f.Err(); err != nil {
			return err
		}
		// as lojas já ligadas à conta e fora do acesso do usuário ficam como estão; ele só liga a conta às lojas dele
		var preservar []uuid.UUID
		if restrito && id != uuid.Nil {
			rows, err := tx.Query(ctx, `SELECT loja_id FROM conta_bancaria_lojas WHERE conta_id = $1`, id)
			if err != nil {
				return err
			}
			atuais, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
			if err != nil {
				return err
			}
			for _, l := range atuais {
				if !slices.Contains(permitidas, l) {
					preservar = append(preservar, l)
				}
			}
		}
		for _, l := range in.LojaIDs {
			if restrito && !slices.Contains(permitidas, l) && !slices.Contains(preservar, l) {
				return apperr.SemAcessoLoja()
			}
		}
		in.LojaIDs = append(slices.Clone(in.LojaIDs), preservar...)
		acao := "atualizada"
		if id == uuid.Nil {
			id, acao = uuid.Must(uuid.NewV7()), "criada"
			if _, err := tx.Exec(ctx, `INSERT INTO contas_bancarias (id, tenant_id, nome) VALUES ($1, app_tenant(), $2)`, id, in.Nome); err != nil {
				return db.ConflitoEmCampo(err, "nome", "Já existe uma conta com este nome.", "periodo_fechado")
			}
		} else {
			antes, err := obterConta(ctx, tx, id)
			if err != nil {
				return err
			}
			if err := edicao.ConferirLinha(ctx, tx, in.Versao, "Conta bancária", `SELECT updated_at FROM contas_bancarias WHERE id = $1 FOR NO KEY UPDATE`, id); err != nil {
				return err
			}
			// a agência e a conta entram no boleto e na numeração dele; o que ainda vai conversar com o banco trava a troca
			if strings.TrimSpace(in.Agencia) != antes.Agencia || strings.TrimSpace(in.Conta) != antes.Conta {
				var emUso bool
				if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM boletos WHERE conta_bancaria_id = $1 AND (situacao IN ('nao_enviado','enviado','protestado','pendente_confirmacao') OR instrucao IS NOT NULL))`, id).Scan(&emUso); err != nil {
					return err
				}
				if emUso {
					return apperr.Conflict("Esta conta tem boletos em aberto. Cancele-os ou aguarde o retorno antes de trocar a agência ou a conta.")
				}
			}
			// o Itaú monta a cobrança com a agência e a conta: com a conexão feita, o novo valor passa pela mesma conferência do salvar da conexão
			if strings.TrimSpace(in.Agencia) != antes.Agencia || strings.TrimSpace(in.Conta) != antes.Conta {
				if c, err := conexaoDaConta(ctx, tx, id, false); err != nil {
					return err
				} else if c != nil {
					if info, ok := bancoapi.InfoDe(c.Banco); ok && info.ExigeConta {
						if e := bancoapi.ValidarConta(c.Banco, strings.TrimSpace(in.Agencia), strings.TrimSpace(in.Conta), c.Carteira); e != nil {
							f.Add("conta", "A conexão com o "+info.Nome+" por API usa esta conta: "+e.Error()+".")
							return f.Err()
						}
					}
				}
			}
			// quem não enxerga a chave recebe pix_chave vazia; ao salvar sem informar outra, a chave gravada continua
			if in.PixChave == "" && !perms.Has(ctx, permVerChavePix) {
				in.PixTipo, in.PixChave = antes.PixTipo, antes.PixChave
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE contas_bancarias SET nome=$2, banco=$3, agencia=$4, conta=$5, modalidade=$6, codigo_contabil=$7, integracao=$8,
				pix_tipo=nullif($9,''), pix_chave=$10, regra_cpf_cnpj=$11, regra_exata=$12, regra_aproximada=$13, regra_descricao=$14, saldo_inicial=$15, ativo=$16,
				updated_at=greatest(clock_timestamp(), updated_at + interval '1 microsecond')
				WHERE id=$1`,
			id, in.Nome, strings.TrimSpace(in.Banco), strings.TrimSpace(in.Agencia), strings.TrimSpace(in.Conta), in.Modalidade, strings.TrimSpace(in.CodigoContabil), in.Integracao,
			in.PixTipo, in.PixChave, b(in.RegraCPFCNPJ, true), b(in.RegraExata, true), b(in.RegraAproximada, true), b(in.RegraDescricao, false), saldo, b(in.Ativo, true)); err != nil {
			return db.ConflitoEmCampo(err, "nome", "Já existe uma conta com este nome.", "periodo_fechado")
		}
		if _, err := tx.Exec(ctx, `DELETE FROM conta_bancaria_lojas WHERE conta_id = $1`, id); err != nil {
			return err
		}
		for _, l := range in.LojaIDs {
			if _, err := tx.Exec(ctx, `INSERT INTO conta_bancaria_lojas (tenant_id, conta_id, loja_id) VALUES (app_tenant(), $1, $2) ON CONFLICT DO NOTHING`, id, l); err != nil {
				return err
			}
		}
		if out, err = obterConta(ctx, tx, id); err != nil {
			return err
		}
		ocultaPix(ctx, &out)
		return audit.Log(ctx, tx, "conta_bancaria", id, acao, map[string]any{"nome": out.Nome})
	})
	return out, err
}

func (s *Service) ExcluirContaBancaria(ctx context.Context, id uuid.UUID) error {
	if err := perms.Require(ctx, "financeiro.auxiliares.excluir"); err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		c, err := obterConta(ctx, tx, id)
		if err != nil {
			return err
		}
		for _, l := range c.LojaIDs { // a conta some para todas as lojas dela: exige acesso a todas
			if err := perms.RequireLoja(ctx, tx, l); err != nil {
				return err
			}
		}
		var usada bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM lancamentos WHERE conta_bancaria_id = $1) OR EXISTS(SELECT 1 FROM lancamento_baixas WHERE conta_id = $1)
			OR EXISTS(SELECT 1 FROM contas_fixas WHERE conta_bancaria_id = $1) OR EXISTS(SELECT 1 FROM formas_pagamento WHERE conta_bancaria_id = $1)
			OR EXISTS(SELECT 1 FROM extratos WHERE conta_id = $1)`, id).Scan(&usada); err != nil {
			return err
		}
		if usada {
			return apperr.Conflict("Esta conta tem lançamentos, extratos ou formas de pagamento vinculados. Inative-a em vez de excluir.")
		}
		if _, err := tx.Exec(ctx, `DELETE FROM contas_bancarias WHERE id = $1`, id); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "conta_bancaria", id, "excluida", map[string]any{"nome": c.Nome})
	})
}
