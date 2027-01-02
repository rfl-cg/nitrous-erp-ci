// Package migracao traz os dados do GestãoClick para o Nitrous por planilha (XLSX ou CSV): pessoas, itens, saldos de estoque
// e contas em aberto. Cada envio é um lote: o assistente liga as colunas, mostra a prévia (a mesma gravação, desfeita no fim)
// e só grava depois da confirmação. Pessoas e itens são atualizados pela chave natural; saldos e contas não entram duas vezes.
package migracao

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/estoque"
	"nitrous/api/internal/financeiro"
	"nitrous/api/internal/itens"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/planilha"
	"nitrous/api/internal/platform/storage"
	"nitrous/api/internal/platform/texto"
	"nitrous/api/internal/platform/token"
)

const (
	maxBytes  = 15 << 20
	maxLinhas = 10000
	maxErros  = 5000 // erros guardados no lote (o relatório mostra todos); a prévia e a tela mostram os primeiros
	maxTela   = 300
	exemplos  = 20
)

type Service struct {
	db  *db.DB
	cad *cadastros.Service
	it  *itens.Service
	fin *financeiro.Service
	gc  gcConfig // migração pela API oficial (I-21)
	st  storage.Storage
	est *estoque.Service // conferência da migração (MIG-02)
}

func NewService(d *db.DB, cad *cadastros.Service, it *itens.Service, fin *financeiro.Service) *Service {
	return &Service{db: d, cad: cad, it: it, fin: fin}
}

// ParametrosMigracao são as escolhas que valem para o lote inteiro (o que a planilha não diz).
type ParametrosMigracao struct {
	Papel            string     `json:"papel,omitempty" required:"false" enum:"cliente,fornecedor,transportadora," doc:"Pessoas: conteúdo da planilha"`
	TipoItem         string     `json:"tipo_item,omitempty" required:"false" enum:"produto,servico," doc:"Itens: produtos ou serviços"`
	LojaID           *uuid.UUID `json:"loja_id,omitempty" required:"false" doc:"Saldos: a loja que recebe o estoque (vazio: a loja ativa)"`
	TipoConta        string     `json:"tipo_conta,omitempty" required:"false" enum:"receber,pagar," doc:"Contas: a receber ou a pagar"`
	ContaBancariaID  *uuid.UUID `json:"conta_bancaria_id,omitempty" required:"false" doc:"Contas: conta bancária dos lançamentos (vazio: a primeira da loja ativa)"`
	FormaPagamentoID *uuid.UUID `json:"forma_pagamento_id,omitempty" required:"false" doc:"Contas: forma de pagamento dos lançamentos (vazio: a primeira disponível)"`
	PlanoContaID     *uuid.UUID `json:"plano_conta_id,omitempty" required:"false" doc:"Contas: conta do plano (vazio: 2.1.1 Vendas de produtos a receber, 1.2.2 Compras a pagar)"`
}

type ErroMigracao struct {
	Linha    int    `json:"linha" doc:"Linha da planilha (a 1 é o cabeçalho)"`
	Coluna   string `json:"coluna" doc:"Coluna da planilha vinculada ao campo com problema (vazio se não houver)"`
	Campo    string `json:"campo" doc:"Campo do Nitrous"`
	Mensagem string `json:"mensagem"`
	Ref      string `json:"ref" doc:"Nome ou código da linha"`
}

type LoteMigracao struct {
	ID          uuid.UUID          `json:"id"`
	Tipo        Tipo               `json:"tipo" enum:"pessoas,itens,saldos,contas"`
	Arquivo     string             `json:"arquivo"`
	Status      string             `json:"status" enum:"mapeamento,importando,concluida"`
	Colunas     []string           `json:"colunas"`
	Mapeamento  map[string]string  `json:"mapeamento" doc:"coluna da planilha → campo do Nitrous"`
	Campos      []CampoMigracao    `json:"campos" doc:"Campos que as colunas podem preencher"`
	Amostra     [][]string         `json:"amostra"`
	Parametros  ParametrosMigracao `json:"parametros"`
	Total       int                `json:"total" doc:"Linhas de dados da planilha"`
	Criados     int                `json:"criados"`
	Atualizados int                `json:"atualizados"`
	ComErro     int                `json:"com_erro"`
	Erros       []ErroMigracao     `json:"erros" doc:"Primeiros erros; o relatório lista todos"`
	CriadoEm    time.Time          `json:"criado_em"`
	ConcluidoEm *time.Time         `json:"concluido_em,omitempty"`
}

type LinhaPreviaMigracao struct {
	Linha int    `json:"linha"`
	Acao  string `json:"acao" enum:"criar,atualizar,atualizar_por_nome,ignorar,erro"`
	Ref   string `json:"ref"`
}

type PreviaMigracao struct {
	Total            int                   `json:"total"`
	Criar            int                   `json:"criar" doc:"Linhas que entram como registro novo"`
	Atualizar        int                   `json:"atualizar" doc:"Linhas que atualizam um registro que já existe (mesmo CPF/CNPJ ou código)"`
	AtualizarPorNome int                   `json:"atualizar_por_nome" doc:"Entre as atualizações: pessoas localizadas apenas pelo nome, porque a linha não tem CPF/CNPJ (confira antes de importar)"`
	Ignoradas        int                   `json:"ignoradas" doc:"Linhas sem o que migrar (saldo zero)"`
	ComErro          int                   `json:"com_erro"`
	Erros            []ErroMigracao        `json:"erros" doc:"Os primeiros erros (linha, coluna e motivo)"`
	Exemplos         []LinhaPreviaMigracao `json:"exemplos" doc:"Primeiras linhas e a ação prevista para cada uma"`
}

// ---------- Lote ----------

type lote struct {
	LoteMigracao
	chave string
	rows  [][]string
}

func (s *Service) exigir(ctx context.Context, tipo Tipo, p ParametrosMigracao) error {
	if err := perms.Require(ctx, "migracao.executar"); err != nil {
		return err
	}
	switch tipo {
	case Pessoas:
		return perms.Require(ctx, "cadastros."+cadastros.Papel(p.Papel).Plural()+".criar")
	case Itens:
		if p.TipoItem == string(itens.Servico) {
			return perms.Require(ctx, "itens.servicos.criar")
		}
		return perms.Require(ctx, "itens.produtos.criar")
	case Saldos:
		if err := perms.Require(ctx, "estoque.ajustes.criar"); err != nil {
			return err
		}
		if p.LojaID == nil {
			return nil
		}
		// o saldo entra na loja escolhida: só em loja a que o usuário tem acesso
		return s.db.Tx(ctx, func(tx pgx.Tx) error { return perms.RequireLoja(ctx, tx, *p.LojaID) })
	case Contas:
		return perms.Require(ctx, "financeiro."+p.TipoConta+".criar")
	}
	return nil
}

func validarParametros(tipo Tipo, p ParametrosMigracao) error {
	f := apperr.Fields{}
	switch tipo {
	case Pessoas:
		switch cadastros.Papel(p.Papel) {
		case cadastros.Cliente, cadastros.Fornecedor, cadastros.Transportadora:
		default:
			f.Add("papel", "Informe se a planilha contém clientes, fornecedores ou transportadoras.")
		}
	case Itens:
		if p.TipoItem != string(itens.Produto) && p.TipoItem != string(itens.Servico) {
			f.Add("tipo_item", "Informe se a planilha contém produtos ou serviços.")
		}
	case Contas:
		if p.TipoConta != "receber" && p.TipoConta != "pagar" {
			f.Add("tipo_conta", "Informe se são contas a receber ou a pagar.")
		}
	}
	return f.Err()
}

// Iniciar lê a planilha, sugere o mapeamento das colunas e guarda o lote. Nada é gravado nos cadastros.
func (s *Service) Iniciar(ctx context.Context, tipo Tipo, arquivo string, data []byte, p ParametrosMigracao) (LoteMigracao, error) {
	if !tipo.valido() {
		return LoteMigracao{}, apperr.Invalid(map[string]string{"tipo": "Use pessoas, itens, saldos ou contas."})
	}
	if err := validarParametros(tipo, p); err != nil {
		return LoteMigracao{}, err
	}
	if err := s.exigir(ctx, tipo, p); err != nil {
		return LoteMigracao{}, err
	}
	rows, err := lerArquivo(arquivo, data)
	if err != nil {
		return LoteMigracao{}, err
	}
	pr := authctx.Atual(ctx)
	nomeGravado := texto.NomeEnviado(arquivo) // lê pelo nome recebido (a extensão decide o formato); grava o limpo
	l := lote{LoteMigracao: LoteMigracao{ID: uuid.Must(uuid.NewV7()), Tipo: tipo, Arquivo: nomeGravado, Status: "mapeamento", Colunas: rows[0], Mapeamento: sugerir(tipo, rows[0]),
		Campos: camposDe(tipo), Parametros: p, Total: len(rows) - 1, Erros: []ErroMigracao{}, CriadoEm: time.Now()}, chave: token.HashHexDe(data), rows: rows[1:]}
	l.Amostra = l.rows[:min(len(l.rows), 5)]
	linhas, _ := json.Marshal(l.rows)
	mapa, _ := json.Marshal(l.Mapeamento)
	par, _ := json.Marshal(p)
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO migracoes (id, tenant_id, tipo, arquivo, chave, colunas, mapeamento, parametros, linhas, total, created_by)
			VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, $7, $8, $9, $10)`, l.ID, string(tipo), nomeGravado, l.chave, l.Colunas, mapa, par, linhas, l.Total, pr.AtorID())
		if err != nil {
			return err
		}
		// sem o nome do arquivo nem as linhas
		return audit.Log(ctx, tx, "migracao_planilha", l.ID, "arquivo_enviado", map[string]any{"tipo": tipo, "linhas": l.Total})
	})
	return l.LoteMigracao, err
}

func (s *Service) carregar(ctx context.Context, tx pgx.Tx, id uuid.UUID, travar bool) (lote, error) {
	var l lote
	var mapa, par, linhas, erros []byte
	var loja *uuid.UUID
	q := `SELECT id, tipo, arquivo, chave, status, colunas, mapeamento, parametros, linhas, total, criados, atualizados, qtd_erros, erros, loja_id, created_at, concluida_at FROM migracoes WHERE id = $1`
	if travar {
		q += ` FOR UPDATE`
	}
	err := tx.QueryRow(ctx, q, id).Scan(&l.ID, &l.Tipo, &l.Arquivo, &l.chave, &l.Status, &l.Colunas, &mapa, &par, &linhas, &l.Total, &l.Criados, &l.Atualizados, &l.ComErro, &erros, &loja, &l.CriadoEm, &l.ConcluidoEm)
	if err == pgx.ErrNoRows {
		return l, apperr.NotFound("Lote de migração")
	}
	if err != nil {
		return l, err
	}
	if err := perms.RequireLojaOpcional(ctx, tx, loja); err != nil {
		return l, err
	}
	for _, c := range []struct {
		raw     []byte
		destino any
		onde    string
	}{
		{mapa, &l.Mapeamento, "migracoes.mapeamento"},
		{par, &l.Parametros, "migracoes.parametros"},
		{linhas, &l.rows, "migracoes.linhas"},
		{erros, &l.Erros, "migracoes.erros"},
	} {
		if err := db.DecodificarJSON(c.raw, c.destino, c.onde); err != nil {
			return l, err
		}
	}
	if err := perms.RequireLojaOpcional(ctx, tx, l.Parametros.LojaID); err != nil {
		return l, err
	}
	if l.Mapeamento == nil {
		l.Mapeamento = map[string]string{}
	}
	l.Campos = camposDe(l.Tipo)
	l.Amostra = l.rows[:min(len(l.rows), 5)]
	if l.Erros == nil {
		l.Erros = []ErroMigracao{}
	}
	return l, nil
}

// tela devolve o lote para a resposta: só os primeiros erros.
func (l lote) tela() LoteMigracao {
	out := l.LoteMigracao
	if len(out.Erros) > maxTela {
		//texto:ok fatia de ErroMigracao (ROB-33b: não é texto)
		out.Erros = out.Erros[:maxTela]
	}
	if out.Amostra == nil {
		out.Amostra = [][]string{}
	}
	return out
}

func (s *Service) Obter(ctx context.Context, id uuid.UUID) (LoteMigracao, error) {
	if err := perms.Require(ctx, "migracao.executar"); err != nil {
		return LoteMigracao{}, err
	}
	var out LoteMigracao
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		l, err := s.carregar(ctx, tx, id, false)
		out = l.tela()
		return err
	})
	return out, err
}

func (s *Service) Listar(ctx context.Context) ([]LoteMigracao, error) {
	if err := perms.Require(ctx, "migracao.executar"); err != nil {
		return nil, err
	}
	var out []LoteMigracao
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		lojas, restrito, err := perms.Restrito(ctx, tx) // as mesmas lojas que `carregar` confere no lote aberto
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT id, tipo, arquivo, status, parametros, total, criados, atualizados, qtd_erros, created_at, concluida_at FROM migracoes
			WHERE NOT $1::boolean OR ((loja_id IS NULL OR loja_id = ANY($2)) AND (nullif(parametros->>'loja_id', '') IS NULL OR (parametros->>'loja_id')::uuid = ANY($2)))
			ORDER BY created_at DESC LIMIT 50`, restrito, lojas)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (LoteMigracao, error) {
			var l LoteMigracao
			var par []byte
			err := r.Scan(&l.ID, &l.Tipo, &l.Arquivo, &l.Status, &par, &l.Total, &l.Criados, &l.Atualizados, &l.ComErro, &l.CriadoEm, &l.ConcluidoEm)
			if err == nil {
				db.DecodificarJSONOuVazio(ctx, par, &l.Parametros, "migracoes.parametros") // histórico: um lote ilegível não esconde os outros
			}
			l.Colunas, l.Mapeamento, l.Campos, l.Amostra, l.Erros = []string{}, map[string]string{}, camposDe(l.Tipo), [][]string{}, []ErroMigracao{}
			return l, err
		})
		return err
	})
	if out == nil {
		out = []LoteMigracao{}
	}
	return out, err
}

// ---------- Prévia e confirmação ----------

func validarMapa(tipo Tipo, colunas []string, mapa map[string]string) (map[string]string, error) {
	existe := map[string]bool{}
	for _, c := range colunas {
		existe[c] = true
	}
	valido := map[string]bool{}
	for _, c := range camposDe(tipo) {
		valido[c.Chave] = true
	}
	var obrigatorios []planilha.Obrigatorio
	switch tipo {
	case Pessoas:
		obrigatorios = []planilha.Obrigatorio{{Qualquer: []string{"nome", "razao_social"}, Rotulo: "Nome ou Razão social"}}
	case Itens:
		obrigatorios = []planilha.Obrigatorio{{Qualquer: []string{"nome"}, Rotulo: "Nome"}}
	case Saldos:
		obrigatorios = []planilha.Obrigatorio{
			{Qualquer: []string{"quantidade"}, Rotulo: "Quantidade em estoque"},
			{Qualquer: []string{"codigo", "codigo_barras"}, Mensagem: "Vincule uma coluna ao código interno ou ao código de barras do produto."},
		}
	case Contas:
		const msg = "Vincule colunas aos campos Vencimento e Valor."
		obrigatorios = []planilha.Obrigatorio{{Qualquer: []string{"vencimento"}, Mensagem: msg}, {Qualquer: []string{"valor"}, Mensagem: msg}}
	}
	return planilha.LimparMapeamento(mapa, planilha.RegrasMapeamento{Colunas: existe, Campos: valido, Obrigatorios: obrigatorios})
}

// Relatorio é o CSV com todos os erros do lote (linha, coluna, campo e motivo).
func (s *Service) Relatorio(ctx context.Context, id uuid.UUID) ([]byte, string, error) {
	if err := perms.Require(ctx, "migracao.executar"); err != nil {
		return nil, "", err
	}
	var l lote
	err := s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		l, err = s.carregar(ctx, tx, id, false)
		return err
	})
	if err != nil {
		return nil, "", err
	}
	linhas := make([][]string, 0, len(l.Erros))
	for _, e := range l.Erros {
		linhas = append(linhas, []string{fmt.Sprint(e.Linha), e.Coluna, e.Campo, e.Ref, e.Mensagem})
	}
	b, err := planilha.ToCSV([]string{"Linha", "Coluna", "Campo", "Identificação", "Motivo"}, linhas)
	nome := strings.TrimSuffix(strings.TrimSuffix(l.Arquivo, ".xlsx"), ".csv")
	return b, "erros-migracao-" + string(l.Tipo) + "-" + sanitizar(nome) + ".csv", err
}

func sanitizar(s string) string {
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteRune('-')
		}
	}
	return strings.Trim(b.String(), "-")
}

func lerArquivo(nome string, data []byte) ([][]string, error) {
	if len(data) > maxBytes {
		return nil, apperr.InvalidMsg("O arquivo excede 15 MB. Divida a planilha em partes.")
	}
	n := strings.ToLower(nome)
	if !strings.HasSuffix(n, ".xlsx") && !strings.HasSuffix(n, ".csv") {
		return nil, apperr.InvalidMsg("Envie uma planilha .xlsx ou .csv (no Excel: Salvar como).")
	}
	return cadastros.LerPlanilhaAte(nome, data, maxLinhas)
}
