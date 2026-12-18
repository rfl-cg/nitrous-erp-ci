package financeiro

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/adquirentes"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/ordem"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
	"nitrous/api/internal/platform/token"
)

// Conciliação de cartões (CON-01). O arquivo (ou a API) da adquirente diz o que ela vendeu, reteve e vai pagar; o Nitrous
//  1. grava a venda (NSU), as parcelas, os eventos (cancelamento, chargeback) e os depósitos, sem repetir nada;
//  2. casa cada parcela com a conta a receber de cartão (NSU ou autorização no texto da conta; senão valor e data, com tolerância);
//  3. confere a taxa cobrada com a esperada (taxa da forma de pagamento ou a da configuração);
//  4. casa cada depósito com a linha do extrato do banco e, ao conciliar, baixa as contas a receber com a taxa como despesa.
// O que muda de uma adquirente para outra fica no adaptador (internal/adquirentes): aqui nada é da Stone.

const (
	// PermCartoesVer vê a conciliação de cartões; importar e configurar pedem as mesmas permissões de importar um extrato.
	permCartoesVer = "financeiro.receber.ver"
	// Quantas parcelas o casamento automático olha por rodada.
	cartaoLoteCasamento = 2000
	// teto de arquivos enviados à mão por hora e por empresa (cada um é lido e gravado inteiro)
	cartaoImportacoesPorHora = 120
)

// ---------- Tipos ----------

// ConfigAdquirente é a configuração de uma adquirente numa loja.
type ConfigAdquirente struct {
	LojaID          uuid.UUID  `json:"loja_id"`
	Adquirente      string     `json:"adquirente" doc:"Identificador da adquirente (stone, cielo, rede, pagseguro)"`
	ContaBancariaID *uuid.UUID `json:"conta_bancaria_id" doc:"Conta bancária onde a adquirente deposita: as linhas do extrato dela casam com os repasses"`
	ContaNome       string     `json:"conta_bancaria_nome"`
	PlanoTaxaID     *uuid.UUID `json:"plano_taxa_id" doc:"Conta do plano (despesa) onde a taxa da adquirente é lançada na baixa. Vazio = a categoria padrão de tarifas da DRE"`
	PlanoTaxaNome   string     `json:"plano_taxa_nome"`
	ToleranciaDias  int        `json:"tolerancia_dias" doc:"Dias de diferença aceitos entre a previsão da adquirente e o vencimento da conta a receber (e entre o repasse e o extrato)"`
	ToleranciaValor string     `json:"tolerancia_valor" doc:"Diferença de valor aceita no casamento da parcela com a conta a receber e no fechamento do repasse"`
	MDRCredito      string     `json:"mdr_credito" doc:"Taxa esperada no crédito (%), quando a forma de pagamento não tem taxa própria. 0 = não conferir"`
	MDRDebito       string     `json:"mdr_debito" doc:"Taxa esperada no débito (%), quando a forma de pagamento não tem taxa própria. 0 = não conferir"`
	ToleranciaTaxa  string     `json:"tolerancia_taxa" doc:"Diferença de taxa aceita, em pontos percentuais, antes de marcar como divergente"`
	CodigoAfiliacao string     `json:"codigo_afiliacao" doc:"Código do estabelecimento da adquirente nesta loja (StoneCode na Stone, número do estabelecimento — EC — na Cielo, PV na Rede): liga a loja à conexão da Central. Cada código vale para uma loja só"`
	RotuloCodigo    string     `json:"rotulo_codigo" doc:"Nome que a adquirente dá ao código do estabelecimento (StoneCode, número do estabelecimento — EC)"`
	SyncAte         string     `json:"sync_ate" doc:"Último dia trazido pela API (vazio = ainda não sincronizou)"`
	Conectada       bool       `json:"conectada" doc:"Há uma conexão da adquirente na Central de integrações (busca automática pela API)"`
	Salva           bool       `json:"salva" doc:"false = ainda não foi salva (valores padrão)"`
}

type ConfigAdquirenteInput struct {
	LojaID          *uuid.UUID `json:"loja_id,omitempty" required:"false" doc:"Padrão: loja atual"`
	ContaBancariaID *uuid.UUID `json:"conta_bancaria_id,omitempty" required:"false" nullable:"true"`
	PlanoTaxaID     *uuid.UUID `json:"plano_taxa_id,omitempty" required:"false" nullable:"true"`
	ToleranciaDias  *int       `json:"tolerancia_dias,omitempty" required:"false" minimum:"0" maximum:"30"`
	ToleranciaValor string     `json:"tolerancia_valor,omitempty" required:"false"`
	MDRCredito      string     `json:"mdr_credito,omitempty" required:"false"`
	MDRDebito       string     `json:"mdr_debito,omitempty" required:"false"`
	ToleranciaTaxa  string     `json:"tolerancia_taxa,omitempty" required:"false"`
	CodigoAfiliacao *string    `json:"codigo_afiliacao,omitempty" required:"false" maxLength:"20" doc:"StoneCode / número do estabelecimento (EC) da loja (só números). Vazio apaga"`
}

// ImportacaoAdquirente é o resultado de importar um arquivo (ou um dia da API).
type ImportacaoAdquirente struct {
	ArquivoID       *uuid.UUID `json:"arquivo_id" doc:"Vazio quando o arquivo já tinha sido importado"`
	Repetido        bool       `json:"repetido" doc:"O mesmo arquivo já foi importado antes: nada foi gravado"`
	Adquirente      string     `json:"adquirente"`
	Nome            string     `json:"nome"`
	DataReferencia  string     `json:"data_referencia"`
	Transacoes      int        `json:"transacoes" doc:"Vendas no arquivo"`
	Parcelas        int        `json:"parcelas"`
	Novas           int        `json:"novas" doc:"Vendas que ainda não existiam"`
	Atualizadas     int        `json:"atualizadas" doc:"Vendas, parcelas ou eventos que já existiam e mudaram (pagamento, taxa, cancelamento)"`
	Eventos         int        `json:"eventos" doc:"Cancelamentos e chargebacks novos"`
	Pagamentos      int        `json:"pagamentos" doc:"Repasses novos"`
	CasadasContas   int        `json:"casadas_contas" doc:"Parcelas casadas agora com uma conta a receber"`
	SemConta        int        `json:"sem_conta" doc:"Parcelas do arquivo ainda sem conta a receber"`
	Divergentes     int        `json:"divergentes" doc:"Parcelas com taxa diferente da esperada"`
	PagamentosLinha int        `json:"pagamentos_com_linha" doc:"Repasses para os quais já existe uma linha no extrato do banco"`
	Mensagem        string     `json:"mensagem"`
}

// ---------- Permissões e loja ----------

func exigirVerCartoes(ctx context.Context) error { return perms.Require(ctx, permCartoesVer) }

func exigirCartoes(ctx context.Context) error {
	if err := exigirVerCartoes(ctx); err != nil {
		return err
	}
	return exigirExtrato(ctx)
}

func adquirenteDe(id string) (adquirentes.Adquirente, error) {
	a, ok := adquirentes.Obter(strings.TrimSpace(strings.ToLower(id)))
	if !ok {
		return nil, apperr.Invalid(map[string]string{"adquirente": "Adquirente desconhecida."})
	}
	return a, nil
}

func lojaCartao(ctx context.Context, tx pgx.Tx, informada *uuid.UUID) (uuid.UUID, error) {
	var id uuid.UUID
	if informada != nil {
		id = *informada
	}
	loja, err := perms.LojaAlvo(ctx, tx, id)
	if err != nil {
		return uuid.Nil, err
	}
	if loja == uuid.Nil {
		err = tx.QueryRow(ctx, `SELECT id FROM lojas ORDER BY created_at LIMIT 1`).Scan(&loja)
	}
	return loja, err
}

// ---------- Configuração ----------

type cfgCartao struct {
	LojaID                                   uuid.UUID
	ContaID, PlanoID                         *uuid.UUID
	TolDias                                  int
	TolValor, MDRCredito, MDRDebito, TolTaxa decimal.Decimal
	Codigo                                   string
	SyncAte                                  *time.Time
	Salva                                    bool
}

func padraoCfg(loja uuid.UUID) cfgCartao {
	return cfgCartao{LojaID: loja, TolDias: 3, TolValor: decimal.RequireFromString("0.05"), TolTaxa: decimal.RequireFromString("0.10")}
}

func lerCfg(ctx context.Context, tx pgx.Tx, adq string, loja uuid.UUID) (cfgCartao, error) {
	c := padraoCfg(loja)
	err := tx.QueryRow(ctx, `SELECT conta_bancaria_id, plano_taxa_id, tolerancia_dias, tolerancia_valor, mdr_credito, mdr_debito, tolerancia_taxa, sync_ate, codigo
		FROM cartao_config WHERE adquirente = $1 AND loja_id = $2`, adq, loja).Scan(&c.ContaID, &c.PlanoID, &c.TolDias, &c.TolValor, &c.MDRCredito, &c.MDRDebito, &c.TolTaxa, &c.SyncAte, &c.Codigo)
	if errors.Is(err, pgx.ErrNoRows) {
		return c, nil
	}
	c.Salva = err == nil
	return c, err
}

func (s *Service) cfgParaTela(ctx context.Context, tx pgx.Tx, adq string, c cfgCartao) (ConfigAdquirente, error) {
	out := ConfigAdquirente{LojaID: c.LojaID, Adquirente: adq, RotuloCodigo: adquirentes.RotuloCodigo(adq), ContaBancariaID: c.ContaID, PlanoTaxaID: c.PlanoID, ToleranciaDias: c.TolDias, ToleranciaValor: num.S2(c.TolValor),
		MDRCredito: c.MDRCredito.StringFixed(2), MDRDebito: c.MDRDebito.StringFixed(2), ToleranciaTaxa: c.TolTaxa.StringFixed(2), SyncAte: num.DStr(c.SyncAte), CodigoAfiliacao: c.Codigo, Salva: c.Salva}
	if c.ContaID != nil {
		if err := tx.QueryRow(ctx, `SELECT nome FROM contas_bancarias WHERE id = $1`, *c.ContaID).Scan(&out.ContaNome); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return out, err
		}
	}
	if c.PlanoID != nil {
		if err := tx.QueryRow(ctx, `SELECT codigo || ' ' || nome FROM plano_contas WHERE id = $1`, *c.PlanoID).Scan(&out.PlanoTaxaNome); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return out, err
		}
	}
	if s.cartoes != nil && s.cartoes.conectorDe(adq) != nil {
		cs, err := s.cartoes.Integracoes.ConexoesAtivas(ctx, adq)
		if err != nil {
			return out, err
		}
		for _, x := range cs {
			if (x.Estado == "conectada" || x.Estado == "erro") && c.Codigo != "" && x.ExtContaID == c.Codigo {
				out.Conectada = true
			}
		}
	}
	return out, nil
}

// ObterConfigCartao devolve a configuração (ou os valores padrão) da adquirente na loja. Exige financeiro.receber.ver.
func (s *Service) ObterConfigCartao(ctx context.Context, adq string, lojaID *uuid.UUID) (ConfigAdquirente, error) {
	if err := exigirVerCartoes(ctx); err != nil {
		return ConfigAdquirente{}, err
	}
	var out ConfigAdquirente
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		loja, err := lojaCartao(ctx, tx, lojaID) // a loja (S-04) antes da adquirente: sem acesso à loja é 403, não 422
		if err != nil {
			return err
		}
		if _, err := adquirenteDe(adq); err != nil {
			return err
		}
		c, err := lerCfg(ctx, tx, adq, loja)
		if err != nil {
			return err
		}
		out, err = s.cfgParaTela(ctx, tx, adq, c)
		return err
	})
	return out, err
}

// SalvarConfigCartao grava a conta do banco, a conta do plano da taxa, as tolerâncias e as taxas esperadas. Exige importar extrato.
// A taxa esperada nova vale já: as parcelas da loja são conferidas de novo.
func (s *Service) SalvarConfigCartao(ctx context.Context, adq string, in ConfigAdquirenteInput) (ConfigAdquirente, error) {
	if err := exigirCartoes(ctx); err != nil {
		return ConfigAdquirente{}, err
	}
	if _, err := adquirenteDe(adq); err != nil {
		return ConfigAdquirente{}, err
	}
	var out ConfigAdquirente
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		loja, err := lojaCartao(ctx, tx, in.LojaID)
		if err != nil {
			return err
		}
		c, err := lerCfg(ctx, tx, adq, loja)
		if err != nil {
			return err
		}
		f := apperr.Fields{}
		if in.ContaBancariaID != nil {
			if *in.ContaBancariaID == uuid.Nil {
				c.ContaID = nil
			} else {
				if err := confere(ctx, tx, f, "conta_bancaria_id", "contas", *in.ContaBancariaID); err != nil {
					return err
				}
				c.ContaID = in.ContaBancariaID
			}
		}
		if in.PlanoTaxaID != nil {
			if *in.PlanoTaxaID == uuid.Nil {
				c.PlanoID = nil
			} else {
				if err := confere(ctx, tx, f, "plano_taxa_id", "planos", *in.PlanoTaxaID); err != nil {
					return err
				}
				if f["plano_taxa_id"] == "" {
					var mov string
					if err := tx.QueryRow(ctx, `SELECT movimentacao FROM plano_contas WHERE id = $1`, *in.PlanoTaxaID).Scan(&mov); err != nil {
						return err
					}
					if mov != "pagamento" {
						f.Add("plano_taxa_id", "Escolha uma conta de pagamento (despesa) do plano de contas.")
					}
				}
				c.PlanoID = in.PlanoTaxaID
			}
		}
		if in.CodigoAfiliacao != nil {
			cod := strings.TrimSpace(*in.CodigoAfiliacao)
			if len(cod) > 20 || (cod != "" && !br.SoDigitos(cod)) {
				f.Add("codigo_afiliacao", "Informe só números.")
			}
			c.Codigo = cod
		}
		if in.ToleranciaDias != nil {
			c.TolDias = *in.ToleranciaDias
		}
		pct := func(campo, v string, alvo *decimal.Decimal) {
			if strings.TrimSpace(v) == "" {
				return
			}
			d := num.Dec(f, campo, v)
			if d.IsNegative() || d.GreaterThanOrEqual(decimal.NewFromInt(100)) {
				f.Add(campo, "Informe uma porcentagem entre 0 e 100.")
			}
			*alvo = d
		}
		if strings.TrimSpace(in.ToleranciaValor) != "" {
			d := num.Moeda(f, "tolerancia_valor", in.ToleranciaValor)
			if d.IsNegative() || d.GreaterThan(decimal.NewFromInt(50)) {
				f.Add("tolerancia_valor", "Informe um valor entre 0,00 e 50,00.")
			}
			c.TolValor = d
		}
		pct("mdr_credito", in.MDRCredito, &c.MDRCredito)
		pct("mdr_debito", in.MDRDebito, &c.MDRDebito)
		pct("tolerancia_taxa", in.ToleranciaTaxa, &c.TolTaxa)
		if err := f.Err(); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO cartao_config (loja_id, adquirente, conta_bancaria_id, plano_taxa_id, tolerancia_dias, tolerancia_valor, mdr_credito, mdr_debito, tolerancia_taxa, codigo)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
			ON CONFLICT (tenant_id, loja_id, adquirente) DO UPDATE SET conta_bancaria_id = EXCLUDED.conta_bancaria_id, plano_taxa_id = EXCLUDED.plano_taxa_id,
			  tolerancia_dias = EXCLUDED.tolerancia_dias, tolerancia_valor = EXCLUDED.tolerancia_valor, mdr_credito = EXCLUDED.mdr_credito, mdr_debito = EXCLUDED.mdr_debito,
			  tolerancia_taxa = EXCLUDED.tolerancia_taxa, codigo = EXCLUDED.codigo, updated_at = now()`,
			loja, adq, c.ContaID, c.PlanoID, c.TolDias, c.TolValor, c.MDRCredito, c.MDRDebito, c.TolTaxa, c.Codigo); err != nil {
			return db.UnicaEmCampo(err, "codigo_afiliacao", "Este "+adquirentes.RotuloCodigo(adq)+" já está em outra loja.")
		}
		c.Salva = true
		if _, err := conferirTaxasCartao(ctx, tx, loja, c, nil); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "cartao_config", loja, "salvar", map[string]any{"adquirente": adq}); err != nil {
			return err
		}
		out, err = s.cfgParaTela(ctx, tx, adq, c)
		return err
	})
	return out, err
}

// ---------- Importação ----------

func dataOuNil(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	d := br.DiaCivil(t)
	return &d
}

// ImportarArquivoCartao lê o arquivo de conciliação da adquirente e grava o que for novo. O mesmo arquivo (mesmo conteúdo) nunca
// entra duas vezes; uma venda que aparece em arquivos de dias diferentes (captura, pagamento, cancelamento) é completada, não repetida.
// Exige financeiro.baixar e ver extrato.
func (s *Service) ImportarArquivoCartao(ctx context.Context, adq, nome string, conteudo []byte, lojaID *uuid.UUID) (ImportacaoAdquirente, error) {
	if err := exigirCartoes(ctx); err != nil {
		return ImportacaoAdquirente{}, err
	}
	ad, err := adquirenteDe(adq)
	if err != nil {
		return ImportacaoAdquirente{}, err
	}
	// DUP-95: o teto é conferido aqui, no service (vale para o HTTP e para quem mais chamar; ainda não há ferramenta MCP), antes de ir ao banco contar a janela de uma hora; o texto é o do Descompactar
	if len(conteudo) > adquirentes.MaxBytes {
		return ImportacaoAdquirente{}, apperr.InvalidMsg("Arquivo grande demais.")
	}
	var recentes int
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT count(*) FROM cartao_arquivos WHERE origem = 'arquivo' AND created_at > now() - interval '1 hour'`).Scan(&recentes)
	}); err != nil {
		return ImportacaoAdquirente{}, err
	}
	if recentes >= cartaoImportacoesPorHora {
		return ImportacaoAdquirente{}, apperr.TooManyRequests("Muitos arquivos importados na última hora. Tente de novo em alguns minutos.", 10*time.Minute)
	}
	return s.importarCartao(ctx, ad, texto.NomeEnviado(nome), "arquivo", conteudo, lojaID)
}

func (s *Service) importarCartao(ctx context.Context, ad adquirentes.Adquirente, nome, origem string, conteudo []byte, lojaID *uuid.UUID) (ImportacaoAdquirente, error) {
	puro, err := adquirentes.Descompactar(conteudo)
	if err != nil {
		return ImportacaoAdquirente{}, apperr.InvalidMsg(strings.TrimRight(texto.Capitalizar(err.Error()), ".") + ".")
	}
	arq, err := ad.Ler(nome, puro)
	if err != nil {
		return ImportacaoAdquirente{}, apperr.InvalidMsg(strings.TrimRight(texto.Capitalizar(err.Error()), ".") + ".")
	}
	hash := token.HashHexDe(puro)
	out := ImportacaoAdquirente{Adquirente: ad.ID(), Nome: nome, Transacoes: len(arq.Transacoes), DataReferencia: dataStr(arq.DataReferencia)}
	for _, t := range arq.Transacoes {
		out.Parcelas += len(t.Parcelas)
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		loja, err := lojaCartao(ctx, tx, lojaID)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1::text, 0))`, "cartoes:"+ad.ID()+":"+loja.String()); err != nil {
			return err
		}
		var ja uuid.UUID
		e := tx.QueryRow(ctx, `SELECT id FROM cartao_arquivos WHERE adquirente = $1 AND loja_id = $2 AND hash = $3`, ad.ID(), loja, hash).Scan(&ja)
		if e == nil {
			out.Repetido = true
			out.Mensagem = "Este arquivo já foi importado antes: nada mudou."
			return nil
		}
		if !errors.Is(e, pgx.ErrNoRows) {
			return e
		}
		cfg, err := lerCfg(ctx, tx, ad.ID(), loja)
		if err != nil {
			return err
		}
		p := authctx.Atual(ctx)
		arquivoID := uuid.Must(uuid.NewV7())
		var criador *uuid.UUID
		if a := p.AtorID(); a != uuid.Nil {
			criador = &a
		}
		if _, err := tx.Exec(ctx, `INSERT INTO cartao_arquivos (id, loja_id, adquirente, nome, hash, origem, codigo, data_referencia, importado_por, created_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`, arquivoID, loja, ad.ID(), nome, hash, origem, arq.Codigo, dataOuNil(arq.DataReferencia), p.Nome, criador); err != nil {
			return err
		}
		// tocadas: vendas a recalcular; novas e atualizadas: o que o arquivo criou ou mudou (também pela liquidação por resumo)
		tocadas, novas, atualizadas := map[uuid.UUID]bool{}, map[uuid.UUID]bool{}, map[uuid.UUID]bool{}
		for _, t := range arq.Transacoes {
			id, novo, mudou, ev, err := gravarTransacaoCartao(ctx, tx, loja, ad.ID(), arquivoID, t)
			if err != nil {
				return err
			}
			tocadas[id] = true
			out.Eventos += ev
			switch {
			case novo:
				novas[id] = true
			case mudou || ev > 0:
				atualizadas[id] = true
			}
		}
		for _, pg := range arq.Pagamentos {
			tag, err := tx.Exec(ctx, `INSERT INTO cartao_pagamentos (loja_id, adquirente, chave, data, valor, carteira, banco, agencia, conta, arquivo_id)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10) ON CONFLICT (tenant_id, adquirente, chave) DO NOTHING`,
				loja, ad.ID(), pg.Chave, dataOuNil(pg.Data), pg.Valor.Round(2), pg.Carteira, pg.Banco, pg.Agencia, pg.Conta, arquivoID)
			if err != nil {
				return err
			}
			out.Pagamentos += int(tag.RowsAffected())
		}
		// Liquidações por resumo (Rede): guardadas e aplicadas nas parcelas, na ordem em que chegarem (venda antes ou depois do pagamento).
		grupos := map[string]bool{}
		for _, lq := range arq.Liquidacoes {
			if lq.Grupo == "" || lq.Numero < 1 || lq.Data.IsZero() {
				continue
			}
			if _, err := tx.Exec(ctx, `INSERT INTO cartao_liquidacoes (loja_id, adquirente, grupo, numero, data, pagamento_chave, antecipada, arquivo_id, encargos, bruto_rv)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10) ON CONFLICT (tenant_id, adquirente, grupo, numero) DO NOTHING`,
				loja, ad.ID(), lq.Grupo, lq.Numero, dataOuNil(lq.Data), lq.PagamentoChave, lq.Antecipada, arquivoID, lq.Encargos.Round(2), lq.BrutoRV.Round(2)); err != nil {
				return err
			}
			grupos[lq.Grupo] = true
		}
		for _, t := range arq.Transacoes {
			if t.Grupo != "" {
				grupos[t.Grupo] = true
			}
		}
		for _, g := range slices.Sorted(maps.Keys(grupos)) { // ordem fixa: o rateio dos encargos sai sempre igual (ROB-79)
			afetadas, err := aplicarLiquidacoesGrupo(ctx, tx, loja, ad.ID(), g)
			if err != nil {
				return err
			}
			for _, id := range afetadas {
				tocadas[id], atualizadas[id] = true, true
			}
			ratados, err := ratearEncargosGrupo(ctx, tx, loja, ad.ID(), g)
			if err != nil {
				return err
			}
			for _, id := range ratados {
				tocadas[id], atualizadas[id] = true, true
			}
		}
		out.Novas = len(novas)
		for id, mudou := range atualizadas {
			if mudou && !novas[id] {
				out.Atualizadas++
			}
		}
		ids := ordem.UUIDs(tocadas) // ordem fixa: recalcula as vendas sempre na mesma ordem (ROB-79)
		for _, id := range ids {
			if err := recalcularSituacaoCartao(ctx, tx, id); err != nil {
				return err
			}
		}
		res, err := reprocessarCartoes(ctx, tx, loja, ad.ID(), cfg, ids)
		if err != nil {
			return err
		}
		out.CasadasContas, out.SemConta, out.Divergentes, out.PagamentosLinha = res.Casadas, res.SemConta, res.Divergentes, res.PagamentosComLinha
		if _, err := tx.Exec(ctx, `UPDATE cartao_arquivos SET transacoes = $2, parcelas = $3, pagamentos = $4, novas = $5, atualizadas = $6 WHERE id = $1`,
			arquivoID, out.Transacoes, out.Parcelas, out.Pagamentos, out.Novas, out.Atualizadas); err != nil {
			return err
		}
		out.ArquivoID = &arquivoID
		out.Mensagem = mensagemImportacaoCartoes(out.Transacoes, out.Novas, out.Atualizadas, out.Pagamentos)
		return audit.Log(ctx, tx, "cartao_arquivo", arquivoID, "importar", map[string]any{"adquirente": ad.ID(), "origem": origem, "transacoes": out.Transacoes, "novas": out.Novas})
	})
	return out, err
}

// mensagemImportacaoCartoes é o resumo da importação de um arquivo da adquirente: «1 venda lida: 1 nova, 0 atualizadas, …».
func mensagemImportacaoCartoes(transacoes, novas, atualizadas, pagamentos int) string {
	return texto.Plural(transacoes, "venda lida", "vendas lidas") + ": " + texto.Plural(novas, "nova", "novas") + ", " +
		texto.Plural(atualizadas, "atualizada", "atualizadas") + ", " + texto.Plural(pagamentos, "repasse novo", "repasses novos") + "."
}

func dataStr(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format("2006-01-02")
}

// gravarTransacaoCartao junta a venda do arquivo com a que já existe (mesmo NSU): a captura preenche bandeira, valor e autorização;
// a liquidação preenche a data real, a taxa e a antecipação; um arquivo repetido não muda nada.
func gravarTransacaoCartao(ctx context.Context, tx pgx.Tx, loja uuid.UUID, adq string, arquivo uuid.UUID, t adquirentes.Transacao) (id uuid.UUID, novo, mudou bool, eventosNovos int, err error) {
	bruto := t.Bruto
	if bruto.IsZero() {
		for _, p := range t.Parcelas {
			bruto = bruto.Add(p.Bruto)
		}
	}
	nparc := t.NumParcelas
	if nparc < 1 {
		nparc = max(len(t.Parcelas), 1)
	}
	var cap *time.Time
	if !t.CapturadaEm.IsZero() {
		c := t.CapturadaEm
		cap = &c
	}
	// existente?
	var lojaEx uuid.UUID
	var capturadaEx bool
	e := tx.QueryRow(ctx, `SELECT id, loja_id, capturada FROM cartao_transacoes WHERE adquirente = $1 AND chave = $2 FOR UPDATE`, adq, t.Chave).Scan(&id, &lojaEx, &capturadaEx)
	switch {
	case errors.Is(e, pgx.ErrNoRows):
		id = uuid.Must(uuid.NewV7())
		if _, err = tx.Exec(ctx, `INSERT INTO cartao_transacoes (id, loja_id, adquirente, chave, ref_externa, capturada_em, metodo, bandeira, autorizacao, cartao, terminal, num_parcelas, valor_bruto, valor_cancelado, capturada, arquivo_id, grupo)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17)`,
			id, loja, adq, t.Chave, t.RefExterna, cap, t.Metodo, t.Bandeira, t.Autorizacao, t.Cartao, t.Terminal, nparc, bruto.Round(2), t.Cancelado.Round(2), t.Capturada, arquivo, t.Grupo); err != nil {
			// outra importação (de outra loja) gravou o mesmo NSU no meio
			err = db.UnicaEmConflito(err, "A venda "+t.Chave+" já foi importada em outra loja.")
			return
		}
		novo = true
	case e != nil:
		err = e
		return
	default:
		if lojaEx != loja { // a mesma venda não muda de loja
			err = apperr.Conflict("A venda " + t.Chave + " já foi importada em outra loja.")
			return
		}
		// captura: sobrescreve os dados da venda; liquidação ou evento: só completa o que faltava
		tag, e2 := tx.Exec(ctx, `UPDATE cartao_transacoes SET
				ref_externa  = CASE WHEN $2 <> '' THEN $2 ELSE ref_externa END,
				capturada_em = coalesce($3, capturada_em),
				metodo       = CASE WHEN $4 <> '' THEN $4 ELSE metodo END,
				bandeira     = CASE WHEN $5 <> '' THEN $5 ELSE bandeira END,
				autorizacao  = CASE WHEN $6 <> '' THEN $6 ELSE autorizacao END,
				cartao       = CASE WHEN $7 <> '' THEN $7 ELSE cartao END,
				terminal     = CASE WHEN $8 <> '' THEN $8 ELSE terminal END,
				num_parcelas = CASE WHEN $9 THEN $10 ELSE num_parcelas END,
				valor_bruto  = CASE WHEN $9 THEN $11 WHEN valor_bruto = 0 THEN $11 ELSE valor_bruto END,
				valor_cancelado = greatest(valor_cancelado, $12),
				capturada    = capturada OR $9,
				updated_at   = now()
			WHERE id = $1 AND (
				ref_externa IS DISTINCT FROM CASE WHEN $2 <> '' THEN $2 ELSE ref_externa END
				OR capturada_em IS DISTINCT FROM coalesce($3, capturada_em)
				OR metodo IS DISTINCT FROM CASE WHEN $4 <> '' THEN $4 ELSE metodo END
				OR bandeira IS DISTINCT FROM CASE WHEN $5 <> '' THEN $5 ELSE bandeira END
				OR autorizacao IS DISTINCT FROM CASE WHEN $6 <> '' THEN $6 ELSE autorizacao END
				OR (capturada <> true AND $9)
				OR (valor_bruto = 0 AND $11 <> 0)
				OR valor_cancelado < $12)`,
			id, t.RefExterna, cap, t.Metodo, t.Bandeira, t.Autorizacao, t.Cartao, t.Terminal, t.Capturada, nparc, bruto.Round(2), t.Cancelado.Round(2))
		if e2 != nil {
			err = e2
			return
		}
		mudou = tag.RowsAffected() > 0
		if t.Grupo != "" { // o resumo de vendas vem da captura; a liquidação não o troca
			if _, e3 := tx.Exec(ctx, `UPDATE cartao_transacoes SET grupo = $2 WHERE id = $1 AND grupo = ''`, id, t.Grupo); e3 != nil {
				err = e3
				return
			}
		}
	}
	for _, p := range t.Parcelas {
		var inserido bool
		e := tx.QueryRow(ctx, `INSERT INTO cartao_parcelas (transacao_id, numero, valor_bruto, valor_liquido, taxa_mdr, taxa_antecipacao, taxa_unica, previsao, pago_em, original_em, antecipada, pagamento_chave, situacao)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, CASE WHEN $9::date IS NOT NULL THEN 'paga' ELSE 'prevista' END)
			ON CONFLICT (tenant_id, transacao_id, numero) DO UPDATE SET
				valor_bruto      = CASE WHEN cartao_parcelas.pago_em IS NOT NULL AND EXCLUDED.pago_em IS NULL THEN cartao_parcelas.valor_bruto ELSE EXCLUDED.valor_bruto END,
				valor_liquido    = CASE WHEN cartao_parcelas.pago_em IS NOT NULL AND EXCLUDED.pago_em IS NULL THEN cartao_parcelas.valor_liquido ELSE EXCLUDED.valor_liquido END,
				taxa_mdr         = CASE WHEN cartao_parcelas.pago_em IS NOT NULL AND EXCLUDED.pago_em IS NULL THEN cartao_parcelas.taxa_mdr ELSE EXCLUDED.taxa_mdr END,
				taxa_antecipacao = CASE WHEN cartao_parcelas.pago_em IS NOT NULL AND EXCLUDED.pago_em IS NULL THEN cartao_parcelas.taxa_antecipacao ELSE EXCLUDED.taxa_antecipacao END,
				taxa_unica       = CASE WHEN cartao_parcelas.pago_em IS NOT NULL AND EXCLUDED.pago_em IS NULL THEN cartao_parcelas.taxa_unica ELSE EXCLUDED.taxa_unica END,
				previsao         = coalesce(EXCLUDED.previsao, cartao_parcelas.previsao),
				pago_em          = coalesce(EXCLUDED.pago_em, cartao_parcelas.pago_em),
				original_em      = coalesce(EXCLUDED.original_em, cartao_parcelas.original_em),
				antecipada       = cartao_parcelas.antecipada OR EXCLUDED.antecipada,
				pagamento_chave  = CASE WHEN EXCLUDED.pagamento_chave <> '' THEN EXCLUDED.pagamento_chave ELSE cartao_parcelas.pagamento_chave END,
				situacao         = CASE WHEN cartao_parcelas.situacao IN ('cancelada', 'chargeback') THEN cartao_parcelas.situacao
				                        WHEN coalesce(EXCLUDED.pago_em, cartao_parcelas.pago_em) IS NOT NULL THEN 'paga' ELSE 'prevista' END,
				revisao          = CASE WHEN cartao_parcelas.revisao <> '' THEN cartao_parcelas.revisao
				                        WHEN cartao_parcelas.pago_em IS NOT NULL AND EXCLUDED.pago_em IS NOT NULL
				                         AND (cartao_parcelas.valor_bruto, cartao_parcelas.valor_liquido, cartao_parcelas.taxa_mdr, cartao_parcelas.taxa_antecipacao, cartao_parcelas.pago_em)
				                             IS DISTINCT FROM (EXCLUDED.valor_bruto, EXCLUDED.valor_liquido, EXCLUDED.taxa_mdr, EXCLUDED.taxa_antecipacao, EXCLUDED.pago_em)
				                        THEN 'Valores ou data mudaram depois do pagamento' ELSE '' END,
				updated_at       = now()
			WHERE (cartao_parcelas.valor_bruto, cartao_parcelas.valor_liquido, cartao_parcelas.taxa_mdr, cartao_parcelas.taxa_antecipacao, cartao_parcelas.previsao, cartao_parcelas.pago_em,
			       cartao_parcelas.pagamento_chave, cartao_parcelas.antecipada, cartao_parcelas.original_em, cartao_parcelas.taxa_unica)
			  IS DISTINCT FROM (
			       CASE WHEN cartao_parcelas.pago_em IS NOT NULL AND EXCLUDED.pago_em IS NULL THEN cartao_parcelas.valor_bruto ELSE EXCLUDED.valor_bruto END,
			       CASE WHEN cartao_parcelas.pago_em IS NOT NULL AND EXCLUDED.pago_em IS NULL THEN cartao_parcelas.valor_liquido ELSE EXCLUDED.valor_liquido END,
			       CASE WHEN cartao_parcelas.pago_em IS NOT NULL AND EXCLUDED.pago_em IS NULL THEN cartao_parcelas.taxa_mdr ELSE EXCLUDED.taxa_mdr END,
			       CASE WHEN cartao_parcelas.pago_em IS NOT NULL AND EXCLUDED.pago_em IS NULL THEN cartao_parcelas.taxa_antecipacao ELSE EXCLUDED.taxa_antecipacao END,
			       coalesce(EXCLUDED.previsao, cartao_parcelas.previsao), coalesce(EXCLUDED.pago_em, cartao_parcelas.pago_em),
			       CASE WHEN EXCLUDED.pagamento_chave <> '' THEN EXCLUDED.pagamento_chave ELSE cartao_parcelas.pagamento_chave END,
			       cartao_parcelas.antecipada OR EXCLUDED.antecipada, coalesce(EXCLUDED.original_em, cartao_parcelas.original_em),
			       CASE WHEN cartao_parcelas.pago_em IS NOT NULL AND EXCLUDED.pago_em IS NULL THEN cartao_parcelas.taxa_unica ELSE EXCLUDED.taxa_unica END)
			RETURNING (xmax = 0)`,
			id, p.Numero, p.Bruto.Round(2), p.Liquido.Round(2), p.TaxaMDR.Round(2), p.TaxaAntecipacao.Round(2), p.TaxaUnica, dataOuNil(p.Previsao), dataOuNil(p.PagoEm), dataOuNil(p.OriginalEm),
			p.Antecipada, p.PagamentoChave).Scan(&inserido)
		switch {
		case errors.Is(e, pgx.ErrNoRows): // nada mudou
		case e != nil:
			err = e
			return
		case !inserido:
			mudou = true
		}
	}
	for _, ev := range t.Eventos {
		tag, e := tx.Exec(ctx, `INSERT INTO cartao_eventos (transacao_id, tipo, chave, parcela, valor, cobrado, data, cobranca_em, motivo)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9) ON CONFLICT (tenant_id, transacao_id, tipo, chave) DO NOTHING`,
			id, ev.Tipo, ev.Chave, ev.Parcela, ev.Valor.Round(2), ev.Cobrado.Round(2), dataOuNil(ev.Data), dataOuNil(ev.Cobranca), ev.Motivo)
		if e != nil {
			err = e
			return
		}
		eventosNovos += int(tag.RowsAffected())
	}
	return
}

// aplicarLiquidacoesGrupo marca como paga, com a data e o depósito guardados, cada parcela ainda prevista das vendas do resumo (grupo)
// que tem liquidação. Devolve as vendas tocadas.
func aplicarLiquidacoesGrupo(ctx context.Context, tx pgx.Tx, loja uuid.UUID, adq, grupo string) ([]uuid.UUID, error) {
	rows, err := tx.Query(ctx, `UPDATE cartao_parcelas p SET pago_em = l.data, pagamento_chave = l.pagamento_chave, situacao = 'paga',
			antecipada = p.antecipada OR l.antecipada, original_em = CASE WHEN l.antecipada AND p.original_em IS NULL THEN p.previsao ELSE p.original_em END, updated_at = now()
		FROM cartao_transacoes t, cartao_liquidacoes l
		WHERE t.id = p.transacao_id AND t.loja_id = $1 AND t.adquirente = $2 AND t.grupo = $3
		  AND l.loja_id = t.loja_id AND l.adquirente = t.adquirente AND l.grupo = t.grupo AND l.numero = p.numero
		  AND p.pago_em IS NULL AND p.situacao = 'prevista'
		RETURNING t.id`, loja, adq, grupo)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

// ratearEncargosGrupo reparte o custo da antecipação de cada liquidação do resumo (Getnet) entre as parcelas dela, na proporção do valor
// bruto, como taxa de antecipação (e tira do líquido). Só mexe nas parcelas antecipadas por essa liquidação que ainda não têm taxa de
// antecipação. Quando as vendas de um resumo chegam em arquivos diferentes, cada parcela leva a sua fatia do bruto do resumo (bruto_rv);
// quando as parcelas já gravadas mais as novas cobrem o resumo inteiro (ou o bruto do resumo não é conhecido), o que resta do custo é
// repartido entre as novas e a última leva os centavos. Sem encargos, não faz nada. Devolve as vendas tocadas.
func ratearEncargosGrupo(ctx context.Context, tx pgx.Tx, loja uuid.UUID, adq, grupo string) ([]uuid.UUID, error) {
	type liq struct {
		numero          int
		chave           string
		encargos, bruto decimal.Decimal
	}
	rows, err := tx.Query(ctx, `SELECT numero, pagamento_chave, encargos, bruto_rv FROM cartao_liquidacoes
		WHERE loja_id = $1 AND adquirente = $2 AND grupo = $3 AND encargos > 0 ORDER BY numero`, loja, adq, grupo)
	if err != nil {
		return nil, err
	}
	liqs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (liq, error) {
		var l liq
		return l, r.Scan(&l.numero, &l.chave, &l.encargos, &l.bruto)
	})
	if err != nil {
		return nil, err
	}
	var tocadas []uuid.UUID
	for _, l := range liqs {
		type parc struct {
			id, transacao uuid.UUID
			bruto, taxa   decimal.Decimal
		}
		rs, err := tx.Query(ctx, `SELECT p.id, t.id, p.valor_bruto, p.taxa_antecipacao FROM cartao_parcelas p JOIN cartao_transacoes t ON t.id = p.transacao_id
			WHERE t.loja_id = $1 AND t.adquirente = $2 AND t.grupo = $3 AND p.numero = $4 AND p.antecipada AND p.pagamento_chave = $5 ORDER BY p.id`,
			loja, adq, grupo, l.numero, l.chave)
		if err != nil {
			return nil, err
		}
		ps, err := pgx.CollectRows(rs, func(r pgx.CollectableRow) (parc, error) {
			var p parc
			return p, r.Scan(&p.id, &p.transacao, &p.bruto, &p.taxa)
		})
		if err != nil {
			return nil, err
		}
		resto, jaBruto := l.encargos, decimal.Zero
		var novas []parc
		var pesos []decimal.Decimal
		for _, p := range ps {
			jaBruto = jaBruto.Add(p.bruto)
			if p.taxa.IsPositive() {
				resto = resto.Sub(p.taxa)
			} else {
				novas = append(novas, p)
				pesos = append(pesos, p.bruto)
			}
		}
		if len(novas) == 0 || !resto.IsPositive() {
			continue
		}
		var partes []decimal.Decimal
		if l.bruto.IsPositive() && jaBruto.LessThan(l.bruto.Sub(decimal.RequireFromString("0.01"))) {
			// o resumo ainda tem vendas por chegar: cada parcela leva a sua fatia do custo do resumo inteiro (sem passar do que resta)
			for _, p := range novas {
				partes = append(partes, l.encargos.Mul(p.bruto).Div(l.bruto).Truncate(2))
			}
		} else {
			partes = num.RatearTruncado(resto, pesos)
		}
		for i, p := range novas {
			if !partes[i].IsPositive() {
				continue
			}
			if _, err := tx.Exec(ctx, `UPDATE cartao_parcelas SET taxa_antecipacao = $2, valor_liquido = greatest(valor_liquido - $2, 0), updated_at = now() WHERE id = $1`, p.id, partes[i]); err != nil {
				return nil, err
			}
			tocadas = append(tocadas, p.transacao)
		}
	}
	return tocadas, nil
}

// recalcularSituacaoCartao deduz a situação da venda e das parcelas dos eventos já gravados (cancelamento total ou parcial, chargeback).
func recalcularSituacaoCartao(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	var bruto decimal.Decimal
	if err := tx.QueryRow(ctx, `SELECT valor_bruto FROM cartao_transacoes WHERE id = $1`, id).Scan(&bruto); err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `SELECT tipo, parcela, valor FROM cartao_eventos WHERE transacao_id = $1`, id)
	if err != nil {
		return err
	}
	type ev struct {
		tipo    string
		parcela int
		valor   decimal.Decimal
	}
	evs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (ev, error) {
		var e ev
		return e, r.Scan(&e.tipo, &e.parcela, &e.valor)
	})
	if err != nil {
		return err
	}
	cancelado := decimal.Zero
	chargeback := false
	canceladas := map[int]bool{}
	cbParcelas := map[int]bool{}
	cbVendaValor := decimal.Zero // chargeback sem número de parcela (Rede, Cielo): vale para a venda inteira quando cobre o valor dela
	for _, e := range evs {
		switch e.tipo {
		case adquirentes.EvCancelamento:
			cancelado = cancelado.Add(e.valor)
			if e.parcela > 0 {
				canceladas[e.parcela] = true
			}
		case adquirentes.EvChargeback:
			chargeback = true
			if e.parcela > 0 {
				cbParcelas[e.parcela] = true
			} else {
				cbVendaValor = cbVendaValor.Add(e.valor)
			}
		}
	}
	situacao := "capturada"
	total := bruto.IsPositive() && cancelado.GreaterThanOrEqual(bruto.Sub(decimal.RequireFromString("0.01")))
	switch {
	case total:
		situacao = "cancelada"
	case chargeback:
		situacao = "chargeback"
	case cancelado.IsPositive():
		situacao = "cancelada_parcial"
	}
	if _, err := tx.Exec(ctx, `UPDATE cartao_transacoes SET situacao = $2, valor_cancelado = greatest(valor_cancelado, $3), updated_at = now() WHERE id = $1 AND (situacao <> $2 OR valor_cancelado < $3)`, id, situacao, cancelado); err != nil {
		return err
	}
	if total { // venda inteira cancelada: o que ainda não foi pago não será pago
		if _, err := tx.Exec(ctx, `UPDATE cartao_parcelas SET situacao = 'cancelada', updated_at = now() WHERE transacao_id = $1 AND situacao = 'prevista'`, id); err != nil {
			return err
		}
	}
	for _, n := range slices.Sorted(maps.Keys(canceladas)) { // ordem fixa: da parcela 1 em diante (ROB-79)
		if _, err := tx.Exec(ctx, `UPDATE cartao_parcelas SET situacao = 'cancelada', updated_at = now() WHERE transacao_id = $1 AND numero = $2 AND situacao = 'prevista'`, id, n); err != nil {
			return err
		}
	}
	if bruto.IsPositive() && cbVendaValor.GreaterThanOrEqual(bruto.Sub(decimal.RequireFromString("0.01"))) { // chargeback parcial: só a situação da venda
		if _, err := tx.Exec(ctx, `UPDATE cartao_parcelas SET situacao = 'chargeback', revisao = CASE WHEN situacao = 'paga' AND revisao = '' THEN 'Chargeback depois do pagamento' ELSE revisao END, updated_at = now() WHERE transacao_id = $1 AND situacao IN ('prevista', 'paga')`, id); err != nil {
			return err
		}
	}
	for _, n := range slices.Sorted(maps.Keys(cbParcelas)) { // ordem fixa: da parcela 1 em diante (ROB-79)
		if _, err := tx.Exec(ctx, `UPDATE cartao_parcelas SET situacao = 'chargeback', revisao = CASE WHEN situacao = 'paga' AND revisao = '' THEN 'Chargeback depois do pagamento' ELSE revisao END, updated_at = now() WHERE transacao_id = $1 AND numero = $2 AND situacao IN ('prevista', 'paga')`, id, n); err != nil {
			return err
		}
	}
	return nil
}
