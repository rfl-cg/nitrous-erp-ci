package notas

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/fiscal/sefaz"
	"nitrous/api/internal/platform/texto"
)

// ---------- Trava de prontidão do vínculo de pagamento (X-36c) ----------
//
// Pela NT 2026.006 v1.01 o autorizador passa a aceitar o grupo YC e o evento 110300 em 14/12/2026, e omitir qualquer um dos dois não
// rejeita. A chave `vincular_pagamento` da loja segue desligada por padrão; este selo só mostra, sem ligar nada, se a loja está
// pronta para ligá-la: XSD embutido do PL 010h v1.03, a chave e o cadastro de transações. Nenhuma chamada externa.

// DataAtivacaoVinculoPagamento é o dia em que o autorizador passa a aceitar o grupo YC e o evento 110300.
const DataAtivacaoVinculoPagamento = "2026-12-14"

const (
	situacaoProntidaoOK      = "ok"
	situacaoProntidaoAtencao = "atencao"
	situacaoProntidaoErro    = "erro"
)

// VerificacaoProntidaoVinculo é uma linha do selo: erro bloqueia o «pronto»; atenção avisa e não bloqueia.
type VerificacaoProntidaoVinculo struct {
	Codigo   string `json:"codigo" enum:"xsd_embutido,chave,cadastro_transacoes"`
	Titulo   string `json:"titulo"`
	Situacao string `json:"situacao" enum:"ok,atencao,erro"`
	Detalhe  string `json:"detalhe"`
}

// ProntidaoVinculoPagamento é o «Pronto para 14/12» da tela de Configurações.
type ProntidaoVinculoPagamento struct {
	Pronto       bool                          `json:"pronto" doc:"Nenhuma verificação com erro"`
	DataAlvo     string                        `json:"data_alvo" doc:"Dia em que o autorizador passa a aceitar o YC e o 110300 (AAAA-MM-DD)"`
	ChaveLigada  bool                          `json:"chave_ligada"`
	Transacoes   int                           `json:"transacoes" doc:"Transações de pagamento cadastradas na loja"`
	Pacote       string                        `json:"pacote" doc:"Pacote de esquemas que o vínculo exige"`
	Verificacoes []VerificacaoProntidaoVinculo `json:"verificacoes"`
}

// montarProntidaoVinculo monta o selo a partir dos fatos já lidos (testável sem banco).
func montarProntidaoVinculo(falhasXSD []string, chaveLigada bool, transacoes int) ProntidaoVinculoPagamento {
	out := ProntidaoVinculoPagamento{DataAlvo: DataAtivacaoVinculoPagamento, ChaveLigada: chaveLigada, Transacoes: transacoes, Pacote: sefaz.PacoteVinculoPagamento, Verificacoes: []VerificacaoProntidaoVinculo{}}
	xsd := VerificacaoProntidaoVinculo{Codigo: "xsd_embutido", Titulo: "Esquemas XSD embutidos", Situacao: situacaoProntidaoOK,
		Detalhe: "Os esquemas embutidos conferem com o " + sefaz.PacoteVinculoPagamento + " (grupo YC e eventos 110300 e 110001)."}
	if len(falhasXSD) > 0 {
		xsd.Situacao, xsd.Detalhe = situacaoProntidaoErro, fmt.Sprintf("Os esquemas embutidos divergem do %s: %s.", sefaz.PacoteVinculoPagamento, falhasXSD[0])
	}
	chave := VerificacaoProntidaoVinculo{Codigo: "chave", Titulo: "Chave «Vincular pagamento à nota»", Situacao: situacaoProntidaoOK}
	if chaveLigada {
		chave.Detalhe = "Ativada nesta loja: as notas com transação selecionada são emitidas com o vínculo."
	} else {
		chave.Detalhe = "Desativada (padrão seguro): as notas são emitidas sem vínculo, o que o autorizador continua aceitando."
	}
	cad := VerificacaoProntidaoVinculo{Codigo: "cadastro_transacoes", Titulo: "Cadastro de transações de pagamento", Situacao: situacaoProntidaoOK}
	switch {
	case transacoes > 0:
		cad.Detalhe = texto.Plural(transacoes, "transação cadastrada", "transações cadastradas") + " nesta loja."
	case chaveLigada:
		cad.Situacao, cad.Detalhe = situacaoProntidaoErro, "A chave está ativada, mas nenhuma transação (Pix, boleto, TED) foi cadastrada: nenhuma nota seria emitida com vínculo."
	default:
		cad.Situacao, cad.Detalhe = situacaoProntidaoAtencao, "Nenhuma transação cadastrada. Cadastre ao menos uma (Auxiliares › Transações de pagamento) antes de ativar a chave."
	}
	out.Verificacoes = append(out.Verificacoes, xsd, chave, cad)
	out.Pronto = true
	for _, v := range out.Verificacoes {
		if v.Situacao == situacaoProntidaoErro {
			out.Pronto = false
		}
	}
	return out
}

// ProntidaoVinculoPagamento lê a chave e o cadastro da loja e confere o pacote de esquemas embutido.
func (s *Service) ProntidaoVinculoPagamento(ctx context.Context, lojaID uuid.UUID) (ProntidaoVinculoPagamento, error) {
	if err := podeVerAux(ctx); err != nil {
		return ProntidaoVinculoPagamento{}, err
	}
	var chave bool
	var transacoes int
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		loja, err := lojaDaEmpresa(ctx, tx, lojaID)
		if err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT vincular_pagamento FROM fiscal_lojas WHERE loja_id = $1), false),
			(SELECT count(*) FROM fiscal_transacoes_pagamento WHERE loja_id = $1)::int`, loja).Scan(&chave, &transacoes); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return ProntidaoVinculoPagamento{}, err
	}
	return montarProntidaoVinculo(sefaz.ConferirEsquemasVinculo(), chave, transacoes), nil
}
