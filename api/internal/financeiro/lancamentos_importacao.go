package financeiro

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/importacao"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/planilha"
	"nitrous/api/internal/platform/texto"
)

// GAP-03: importação de contas a pagar e a receber por planilha. Usa o mesmo assistente de Cadastros e Itens (enviar → ligar
// colunas → conferir linha a linha → importar): a conferência roda as regras de `validarDados` e do fechamento, e cada linha é
// gravada pelo mesmo `Criar` da tela, numa transação própria, para uma linha com problema não derrubar as outras. As linhas
// recusadas ficam no relatório da importação (arquivo de erros). A ligação das colunas fica gravada na importação e a
// próxima planilha do mesmo tipo já abre com ela quando as colunas forem as mesmas. Fora do MCP: envia arquivo.

const xlsxMime = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"

func entidadeImportacao(tipo string) string { return "lancamento_" + tipo }

func tipoDaEntidade(entidade string) (string, bool) {
	t, ok := strings.CutPrefix(entidade, "lancamento_")
	return t, ok && (t == Pagar || t == Receber)
}

var camposLancImport = []struct {
	cadastros.CampoImport
	sinonimos []string
}{
	{cadastros.CampoImport{Chave: "descricao", Nome: "Descrição"}, []string{"descricao", "historico", "descricao do lancamento", "titulo"}},
	{cadastros.CampoImport{Chave: "vencimento", Nome: "Vencimento"}, []string{"vencimento", "data de vencimento", "venc", "vcto"}},
	{cadastros.CampoImport{Chave: "valor", Nome: "Valor"}, []string{"valor", "valor total", "valor do titulo"}},
	{cadastros.CampoImport{Chave: "plano", Nome: "Plano de contas (código ou nome)"}, []string{"plano de contas", "plano", "categoria", "conta contabil", "conta do plano"}},
	{cadastros.CampoImport{Chave: "pessoa", Nome: "Fornecedor / cliente (nome ou CPF/CNPJ)"}, []string{"fornecedor", "cliente", "pessoa", "nome", "cpf/cnpj", "cnpj", "cpf", "documento", "favorecido"}},
	{cadastros.CampoImport{Chave: "competencia", Nome: "Competência"}, []string{"competencia", "data de competencia", "emissao", "data de emissao"}},
	{cadastros.CampoImport{Chave: "centro", Nome: "Centro de custo"}, []string{"centro de custo", "centro", "centro de custos"}},
	{cadastros.CampoImport{Chave: "forma", Nome: "Forma de pagamento"}, []string{"forma de pagamento", "forma", "pagamento"}},
	{cadastros.CampoImport{Chave: "conta", Nome: "Conta bancária"}, []string{"conta bancaria", "conta", "banco"}},
	{cadastros.CampoImport{Chave: "desconto", Nome: "Desconto"}, []string{"desconto"}},
	{cadastros.CampoImport{Chave: "juros", Nome: "Juros"}, []string{"juros", "multa e juros"}},
	{cadastros.CampoImport{Chave: "nfe", Nome: "NF-e"}, []string{"nf-e", "nfe", "nota fiscal", "numero da nota"}},
	{cadastros.CampoImport{Chave: "observacao", Nome: "Observação"}, []string{"observacao", "observacoes", "obs"}},
}

var obrigatoriosLancImport = []string{"descricao", "vencimento", "valor", "plano"}

func camposLanc() []cadastros.CampoImport {
	out := make([]cadastros.CampoImport, 0, len(camposLancImport))
	for _, c := range camposLancImport {
		out = append(out, c.CampoImport)
	}
	return out
}

func sugerirMapeamentoLanc(colunas []string) map[string]string {
	campos := make([]cadastros.CampoComSinonimos, 0, len(camposLancImport))
	for _, c := range camposLancImport {
		campos = append(campos, cadastros.CampoComSinonimos{Chave: c.Chave, Sinonimos: c.sinonimos})
	}
	return cadastros.SugerirMapeamento(colunas, campos, nil)
}

type PreviaLancamentos struct {
	Total     int                      `json:"total"`
	Validas   int                      `json:"validas"`
	Invalidas int                      `json:"invalidas"`
	Linhas    []LinhaPreviaLancamentos `json:"linhas"`
}

type LinhaPreviaLancamentos struct {
	Linha      int      `json:"linha"`
	Nome       string   `json:"nome" doc:"Descrição do lançamento"`
	Vencimento string   `json:"vencimento"`
	Valor      string   `json:"valor"`
	Pessoa     string   `json:"pessoa"`
	Plano      string   `json:"plano"`
	Valida     bool     `json:"valida"`
	Erros      []string `json:"erros"`
}

// importLookup são os cadastros da empresa que a planilha cita por nome ou código.
type importLookup struct {
	planos          map[string]uuid.UUID // código e nome normalizados
	planosNome      map[uuid.UUID]string
	centros, formas map[string]uuid.UUID
	contas          map[string]uuid.UUID
	pessoaDoc       map[string]uuid.UUID
	pessoaNome      map[string]uuid.UUID
	pessoaAmbigua   map[string]bool
	formaPadrao     *uuid.UUID
	contaPadrao     *uuid.UUID
}

func (s *Service) carregarLookup(ctx context.Context, tx pgx.Tx, tipo string) (importLookup, error) {
	l := importLookup{planos: map[string]uuid.UUID{}, planosNome: map[uuid.UUID]string{}, centros: map[string]uuid.UUID{}, formas: map[string]uuid.UUID{},
		contas: map[string]uuid.UUID{}, pessoaDoc: map[string]uuid.UUID{}, pessoaNome: map[string]uuid.UUID{}, pessoaAmbigua: map[string]bool{}}
	pares := func(q string, args []any, f func(id uuid.UUID, a, b string)) error {
		rows, err := tx.Query(ctx, q, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id uuid.UUID
			var a, b string
			if err := rows.Scan(&id, &a, &b); err != nil {
				return err
			}
			f(id, a, b)
		}
		return rows.Err()
	}
	if err := pares(`SELECT id, codigo, nome FROM plano_contas WHERE nivel = 3 AND ativo AND movimentacao = $1`, []any{movimentacao(tipo)}, func(id uuid.UUID, cod, nome string) {
		l.planos[br.Normalize(cod)] = id
		if _, ja := l.planos[br.Normalize(nome)]; !ja {
			l.planos[br.Normalize(nome)] = id
		}
		l.planosNome[id] = cod + " " + nome
	}); err != nil {
		return l, err
	}
	if err := pares(`SELECT id, nome, '' FROM centros_custo ORDER BY nome`, nil, func(id uuid.UUID, nome, _ string) { l.centros[br.Normalize(nome)] = id }); err != nil {
		return l, err
	}
	if err := pares(`SELECT id, nome, '' FROM formas_pagamento WHERE ativo AND disponivel_em IN ('pagar_receber', $1) ORDER BY ordem, nome`, []any{tipo}, func(id uuid.UUID, nome, _ string) {
		l.formas[br.Normalize(nome)] = id
		if l.formaPadrao == nil {
			l.formaPadrao = &id
		}
	}); err != nil {
		return l, err
	}
	if err := pares(`SELECT c.id, c.nome, '' FROM contas_bancarias c WHERE c.ativo AND EXISTS (SELECT 1 FROM conta_bancaria_lojas cl WHERE cl.conta_id = c.id AND cl.loja_id = $1) ORDER BY c.nome`,
		[]any{authctx.Atual(ctx).LojaID}, func(id uuid.UUID, nome, _ string) {
			l.contas[br.Normalize(nome)] = id
			if l.contaPadrao == nil {
				l.contaPadrao = &id
			}
		}); err != nil {
		return l, err
	}
	if err := pares(`SELECT id, nome, coalesce(documento, '') FROM pessoas WHERE deleted_at IS NULL AND ativo`, nil, func(id uuid.UUID, nome, doc string) {
		if d := br.Doc(doc); d != "" {
			if _, ja := l.pessoaDoc[d]; !ja {
				l.pessoaDoc[d] = id
			}
		}
		n := br.Normalize(nome)
		if prev, ja := l.pessoaNome[n]; ja && prev != id {
			l.pessoaAmbigua[n] = true
		}
		l.pessoaNome[n] = id
	}); err != nil {
		return l, err
	}
	return l, nil
}

// linhaParaInput converte uma linha da planilha; os erros de leitura e de vínculo (plano, pessoa…) voltam em erros.
func (l importLookup) linhaParaInput(colunas []string, mapa map[string]string, row []string) (LancamentoInput, LinhaPreviaLancamentos, []string) {
	v := map[string]string{}
	for i, col := range colunas {
		if campo, ok := mapa[col]; ok && campo != "" && i < len(row) {
			v[campo] = strings.TrimSpace(row[i])
		}
	}
	var erros []string
	data := func(campo, rotulo string) string {
		iso, ok := cadastros.DataDaPlanilha(v[campo])
		if !ok {
			erros = append(erros, rotulo+" inválido(a): use dd/mm/aaaa.")
		}
		return iso
	}
	in := LancamentoInput{Descricao: v["descricao"], Vencimento: data("vencimento", "Vencimento"), Competencia: data("competencia", "Competência"),
		Valor: num.SemMilhar(v["valor"]), Desconto: num.SemMilhar(v["desconto"]), Juros: num.SemMilhar(v["juros"]), NFe: v["nfe"], Observacao: v["observacao"]}
	pre := LinhaPreviaLancamentos{Nome: in.Descricao, Vencimento: in.Vencimento, Pessoa: v["pessoa"]}
	if vf := (apperr.Fields{}); in.Valor != "" {
		if d := num.Moeda(vf, "valor", in.Valor); vf.Err() == nil {
			pre.Valor = num.S2(d)
		}
	}
	if in.Vencimento == "" && v["vencimento"] == "" {
		erros = append(erros, "Informe o vencimento.")
	}
	if p := v["plano"]; p == "" {
		erros = append(erros, "Informe o plano de contas.")
	} else if id, ok := l.planos[br.Normalize(p)]; ok {
		in.PlanoContaID = &id
		pre.Plano = l.planosNome[id]
	} else {
		pre.Plano = p
		erros = append(erros, "Plano de contas “"+p+"” não encontrado (use o código ou o nome de uma conta do último nível).")
	}
	if c := v["centro"]; c != "" {
		if id, ok := l.centros[br.Normalize(c)]; ok {
			in.CentroCustoID = &id
		} else {
			erros = append(erros, "Centro de custo “"+c+"” não encontrado.")
		}
	}
	forma, conta := l.formaPadrao, l.contaPadrao
	if f := v["forma"]; f != "" {
		if id, ok := l.formas[br.Normalize(f)]; ok {
			forma = &id
		} else {
			forma = nil
			erros = append(erros, "Forma de pagamento “"+f+"” não encontrada ou indisponível.")
		}
	} else if forma == nil {
		erros = append(erros, "Não há forma de pagamento disponível; cadastre uma.")
	}
	if c := v["conta"]; c != "" {
		if id, ok := l.contas[br.Normalize(c)]; ok {
			conta = &id
		} else {
			conta = nil
			erros = append(erros, "Conta bancária “"+c+"” não encontrada na loja ativa.")
		}
	} else if conta == nil {
		erros = append(erros, "Não há conta bancária na loja ativa.")
	}
	if forma != nil {
		in.FormaPagamentoID = *forma
	}
	if conta != nil {
		in.ContaBancariaID = *conta
	}
	if p := v["pessoa"]; p != "" {
		if id, ok := l.pessoaDoc[chaveDocumento(p)]; ok {
			in.PessoaID = &id
		} else if id, ok := l.pessoaNome[br.Normalize(p)]; ok && l.pessoaAmbigua[br.Normalize(p)] {
			erros = append(erros, "Há mais de uma pessoa chamada “"+p+"”: use o CPF/CNPJ.")
		} else if ok {
			in.PessoaID = &id
		} else {
			erros = append(erros, "Fornecedor/cliente “"+p+"” não encontrado: cadastre antes ou use o CPF/CNPJ.")
		}
	}
	nao := false
	in.Pago = &nao // importação de contas em aberto: a baixa se dá depois, na tela ou pela conciliação
	return in, pre, erros
}

func (s *Service) exigirImportar(ctx context.Context, tipo string) error {
	if err := tipoValido(tipo); err != nil {
		return err
	}
	return perms.Require(ctx, permLanc(tipo, "criar"))
}

func (s *Service) IniciarImportacaoLancamentos(ctx context.Context, tipo, arquivo string, data []byte) (cadastros.Importacao, error) {
	if err := s.exigirImportar(ctx, tipo); err != nil {
		return cadastros.Importacao{}, err
	}
	if err := cadastros.ConferirTamanhoImportacao(data); err != nil {
		return cadastros.Importacao{}, err
	}
	rows, err := cadastros.LerPlanilha(arquivo, data)
	if err != nil {
		return cadastros.Importacao{}, err
	}
	imp := cadastros.Importacao{ID: uuid.Must(uuid.NewV7()), Entidade: entidadeImportacao(tipo), Arquivo: texto.NomeEnviado(arquivo), Status: importacao.StatusMapeamento, Colunas: rows[0],
		Mapeamento: sugerirMapeamentoLanc(rows[0]), Campos: camposLanc(), Total: len(rows) - 1, Erros: []cadastros.LinhaErro{}, CriadoEm: time.Now()}
	imp.Amostra = rows[1:min(len(rows), 6)]
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		// a ligação da última importação concluída vale de novo se todas as colunas dela estão nesta planilha
		var antigo []byte
		if err := tx.QueryRow(ctx, `SELECT mapeamento FROM importacoes WHERE entidade = $1 AND status = 'concluida' ORDER BY created_at DESC LIMIT 1`, imp.Entidade).Scan(&antigo); err == nil {
			var m map[string]string
			if json.Unmarshal(antigo, &m) == nil && len(m) > 0 {
				validos := map[string]bool{}
				for _, c := range camposLancImport {
					validos[c.Chave] = true
				}
				presentes := map[string]bool{}
				for _, c := range rows[0] {
					presentes[c] = true
				}
				todas := true
				for col, campo := range m {
					if !presentes[col] || !validos[campo] {
						todas = false
					}
				}
				if todas {
					imp.Mapeamento = m
				}
			}
		} else if err != pgx.ErrNoRows {
			return err
		}
		return importacao.Repo{}.Criar(ctx, tx, importacao.Rascunho{ID: imp.ID, Entidade: imp.Entidade, Arquivo: arquivo, Colunas: imp.Colunas,
			Mapeamento: imp.Mapeamento, Linhas: rows[1:], Total: imp.Total})
	})
	return imp, err
}

func carregarImportacaoLanc(ctx context.Context, s *Service, tx pgx.Tx, id uuid.UUID) (cadastros.Importacao, string, [][]string, error) {
	var tipo string
	reg, err := importacao.Repo{}.Ler(ctx, tx, id, func(entidade string) error {
		t, ok := tipoDaEntidade(entidade)
		if !ok {
			return apperr.NotFound("Importação")
		}
		tipo = t
		return s.exigirImportar(ctx, t)
	})
	if err != nil {
		return reg.Importacao, "", nil, err
	}
	imp := reg.Importacao
	if imp.Mapeamento == nil {
		imp.Mapeamento = map[string]string{}
	}
	imp.Campos = camposLanc()
	imp.Amostra = reg.Linhas[:min(len(reg.Linhas), 5)]
	return imp, tipo, reg.Linhas, nil
}

func (s *Service) conferirLancamentos(ctx context.Context, tx pgx.Tx, tipo string, imp cadastros.Importacao, rows [][]string) (PreviaLancamentos, []LancamentoInput, error) {
	p := PreviaLancamentos{Total: len(rows), Linhas: []LinhaPreviaLancamentos{}}
	lk, err := s.carregarLookup(ctx, tx, tipo)
	if err != nil {
		return p, nil, err
	}
	out := make([]LancamentoInput, len(rows))
	for i, row := range rows {
		in, pre, erros := lk.linhaParaInput(imp.Colunas, imp.Mapeamento, row)
		pre.Linha = i + 2
		if len(erros) == 0 {
			f := apperr.Fields{}
			d, err := s.validarDados(ctx, tx, tipo, in, f)
			if err != nil {
				return p, nil, err
			}
			if err := f.Err(); err != nil {
				erros = append(erros, cadastros.Mensagens(err)...)
			} else if err := conferirFechamento(ctx, tx, d.competencia); err != nil {
				erros = append(erros, cadastros.Mensagens(err)...)
			}
		}
		pre.Erros = erros
		if pre.Erros == nil {
			pre.Erros = []string{}
		}
		pre.Valida = len(erros) == 0
		if pre.Valida {
			p.Validas++
			out[i] = in
		} else {
			p.Invalidas++
		}
		p.Linhas = append(p.Linhas, pre)
	}
	return p, out, nil
}

func (s *Service) MapearImportacaoLancamentos(ctx context.Context, id uuid.UUID, mapa map[string]string) (PreviaLancamentos, error) {
	var prev PreviaLancamentos
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		imp, tipo, rows, err := carregarImportacaoLanc(ctx, s, tx, id)
		if err != nil {
			return err
		}
		if err := importacao.ExigirMapeamento(imp.Status); err != nil {
			return err
		}
		validos := map[string]bool{}
		for _, c := range camposLancImport {
			validos[c.Chave] = true
		}
		obrigatorios := make([]planilha.Obrigatorio, 0, len(obrigatoriosLancImport))
		for _, k := range obrigatoriosLancImport {
			nome := k
			for _, c := range camposLancImport {
				if c.Chave == k {
					nome = c.Nome
				}
			}
			obrigatorios = append(obrigatorios, planilha.Obrigatorio{Qualquer: []string{k}, Rotulo: nome})
		}
		limpo, err := planilha.LimparMapeamento(mapa, planilha.RegrasMapeamento{
			Campos:              validos,
			Obrigatorios:        obrigatorios,
			MsgCampoInexistente: func(campo string) string { return "Campo desconhecido: " + campo + "." },
		})
		if err != nil {
			return err
		}
		imp.Mapeamento = limpo
		if err := (importacao.Repo{}).GravarMapeamento(ctx, tx, id, limpo); err != nil {
			return err
		}
		prev, _, err = s.conferirLancamentos(ctx, tx, tipo, imp, rows)
		return err
	})
	return prev, err
}

// importacaoParada: uma importação que ficou «importando» por mais disto sem terminar (queda do servidor) pode ser retomada.
const importacaoParada = "5 minutes"

// ConfirmarImportacaoLancamentos reserva a importação antes de gravar (dois cliques ou duas abas não importam duas vezes: quem
// perde recebe 409) e guarda o lançamento de cada linha criada na mesma transação da linha, para uma retomada depois de queda
// pular o que já entrou.
func (s *Service) ConfirmarImportacaoLancamentos(ctx context.Context, id uuid.UUID) (cadastros.Importacao, error) {
	var out cadastros.Importacao
	var tipo string
	var inputs []LancamentoInput
	var prev PreviaLancamentos
	criados := map[string]uuid.UUID{}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		imp, t, rows, err := carregarImportacaoLanc(ctx, s, tx, id)
		if err != nil {
			return err
		}
		var bruto []byte
		err = tx.QueryRow(ctx, `UPDATE importacoes SET status = 'importando', iniciada_at = now()
			WHERE id = $1 AND (status = 'mapeamento' OR (status = 'importando' AND iniciada_at < now() - interval '`+importacaoParada+`')) RETURNING criados`, id).Scan(&bruto)
		if err == pgx.ErrNoRows {
			return apperr.Conflict("Esta importação já foi concluída ou está em andamento.")
		}
		if err != nil {
			return err
		}
		if err := db.DecodificarJSON(bruto, &criados, "importacoes.criados"); err != nil {
			return err
		}
		tipo = t
		prev, inputs, err = s.conferirLancamentos(ctx, tx, tipo, imp, rows)
		return err
	})
	if err != nil {
		return out, err
	}
	erros := []cadastros.LinhaErro{}
	for i, l := range prev.Linhas {
		chave := strconv.Itoa(l.Linha)
		if _, feito := criados[chave]; feito {
			continue
		}
		if !l.Valida {
			erros = append(erros, cadastros.LinhaErro{Linha: l.Linha, Nome: l.Nome, Erros: l.Erros})
			continue
		}
		err := s.db.Tx(ctx, func(tx pgx.Tx) error {
			n, err := s.CriarEmTx(ctx, tx, tipo, inputs[i])
			if err != nil {
				return err
			}
			_, err = tx.Exec(ctx, `UPDATE importacoes SET criados = criados || jsonb_build_object($2::text, $3::text) WHERE id = $1`, id, chave, n.ID.String())
			return err
		})
		if err != nil {
			erros = append(erros, cadastros.LinhaErro{Linha: l.Linha, Nome: l.Nome, Erros: cadastros.Mensagens(err)})
			continue
		}
		criados[chave] = uuid.Nil
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		eb, _ := json.Marshal(erros)
		if _, err := tx.Exec(ctx, `UPDATE importacoes SET status = 'concluida', importados = (SELECT count(*) FROM jsonb_object_keys(criados)), erros = $2, linhas = '[]', concluida_at = now() WHERE id = $1`, id, eb); err != nil {
			return err
		}
		out, _, _, err = carregarImportacaoLanc(ctx, s, tx, id)
		return err
	})
	return out, err
}

func (s *Service) ObterImportacaoLancamentos(ctx context.Context, id uuid.UUID) (cadastros.Importacao, error) {
	var out cadastros.Importacao
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		out, _, _, err = carregarImportacaoLanc(ctx, s, tx, id)
		return err
	})
	return out, err
}

func (s *Service) HistoricoImportacoesLancamentos(ctx context.Context, tipo string) ([]cadastros.Importacao, error) {
	if err := s.exigirImportar(ctx, tipo); err != nil {
		return nil, err
	}
	out := []cadastros.Importacao{}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		out, err = importacao.Repo{}.Listar(ctx, tx, entidadeImportacao(tipo), 50)
		return err
	})
	if out == nil {
		out = []cadastros.Importacao{}
	}
	return out, err
}

func (s *Service) ModeloImportacaoLancamentos(ctx context.Context, tipo string) ([]byte, string, error) {
	if err := s.exigirImportar(ctx, tipo); err != nil {
		return nil, "", err
	}
	header := []string{"Descrição", "Vencimento", "Valor", "Plano de contas", "Fornecedor", "Competência", "Centro de custo", "Forma de pagamento", "Conta bancária", "Desconto", "Juros", "NF-e", "Observação"}
	ex := [][]string{
		{"Aluguel da loja", "10/01/2027", "2.500,00", "1.1.1", "Imobiliária Exemplo", "01/01/2027", "", "", "", "", "", "", "Contrato 2027"},
		{"Energia elétrica", "15/01/2027", "480,90", "Energia elétrica", "", "", "Administrativo", "", "", "", "", "", ""},
	}
	nome := "modelo-contas-a-pagar.xlsx"
	if tipo == Receber {
		header[4] = "Cliente"
		ex = [][]string{
			{"Mensalidade de manutenção", "10/01/2027", "350,00", "2.1.1", "Cliente Exemplo", "01/01/2027", "", "", "", "", "", "", ""},
			{"Venda avulsa", "20/01/2027", "1.200,00", "Venda de mercadorias", "", "", "", "", "", "", "", "", ""},
		}
		nome = "modelo-contas-a-receber.xlsx"
	}
	b, err := planilha.ToXLSX(nomeTipoPlural(tipo), header, ex)
	return b, nome, err
}

func nomeTipoPlural(tipo string) string {
	if tipo == Pagar {
		return "Contas a pagar"
	}
	return "Contas a receber"
}
