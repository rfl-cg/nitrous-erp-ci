package migracao

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	gc "nitrous/api/internal/migracao/gestaoclick"
	"nitrous/api/internal/platform/anexo"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
)

// A prévia lê o GestãoClick (só GET) por inteiro onde há o que analisar (pessoas, produtos, estoque, contas), roda a primeira página de cada um numa transação desfeita
// e monta o que a pessoa precisa conferir antes: o total (ids diferentes), os problemas dos dados e as contas em aberto por idade.

type PreviaRecursoGC struct {
	Recurso    string   `json:"recurso"`
	Titulo     string   `json:"titulo"`
	Total      int      `json:"total" doc:"Registros no GestãoClick (nas lojas vinculadas; o produto das duas lojas é contado uma vez)"`
	JaMigrados int      `json:"ja_migrados" doc:"Já importados em execução anterior (não são importados novamente)"`
	Amostra    int      `json:"amostra" doc:"Registros conferidos na prévia (a primeira página)"`
	Criar      int      `json:"criar"`
	Atualizar  int      `json:"atualizar"`
	Ignorar    int      `json:"ignorar"`
	Aguardam   int      `json:"aguardam" doc:"Dependem de um cadastro ainda não migrado (são importados se ele for executado antes)"`
	ComErro    int      `json:"com_erro"`
	Erros      []ErroGC `json:"erros"`
}

// ProblemaGC é um dado do GestãoClick que merece conferência (não impede a migração, salvo o que o campo diz).
type ProblemaGC struct {
	Tipo      string `json:"tipo" enum:"documento_repetido,sem_documento,sem_ncm,codigo_barras_repetido,codigo_repetido,preco_abaixo_custo,sem_preco,sem_unidade,saldo_negativo"`
	Titulo    string `json:"titulo"`
	LojaGC    string `json:"loja_gc"`
	ExternoID string `json:"externo_id" doc:"id no GestãoClick"`
	Ref       string `json:"ref" doc:"Nome ou código do registro"`
	Detalhe   string `json:"detalhe"`
}

// FaixaContasGC é a quantidade e o valor das contas em aberto de uma faixa de idade do vencimento.
type FaixaContasGC struct {
	Faixa      string `json:"faixa" enum:"a_vencer,ate_30,de_31_a_90,de_91_a_365,mais_de_1_ano"`
	Quantidade int    `json:"quantidade"`
	Valor      string `json:"valor"`
}

// ResumoContasGC é uma loja e um lado (receber ou pagar).
type ResumoContasGC struct {
	Recurso        string          `json:"recurso" enum:"contas_receber,contas_pagar"`
	LojaGC         string          `json:"loja_gc"`
	LojaNome       string          `json:"loja_nome"`
	Faixas         []FaixaContasGC `json:"faixas"`
	Entram         int             `json:"entram" doc:"Entram como contas em aberto"`
	ValorEntram    string          `json:"valor_entram"`
	SoHistorico    int             `json:"so_historico" doc:"Antigas ou desmarcadas: apenas para consulta"`
	ValorHistorico string          `json:"valor_historico"`
}

// ContaRevisaoGC é uma conta vencida que entraria em aberto: a pessoa desmarca o que já foi pago.
type ContaRevisaoGC struct {
	ExternoID  string `json:"externo_id"`
	Recurso    string `json:"recurso" enum:"contas_receber,contas_pagar"`
	LojaGC     string `json:"loja_gc"`
	Ref        string `json:"ref" doc:"Número e descrição"`
	Pessoa     string `json:"pessoa" doc:"Cliente, fornecedor ou funcionário"`
	Vencimento string `json:"vencimento"`
	Valor      string `json:"valor"`
	DiasAtraso int    `json:"dias_atraso"`
}

// ContasPreviaGC é o que a pessoa decide antes de migrar as contas em aberto.
type ContasPreviaGC struct {
	Desde       string           `json:"desde" doc:"Vencidas a partir deste dia (e as a vencer) entram em aberto"`
	Resumo      []ResumoContasGC `json:"resumo"`
	Revisao     []ContaRevisaoGC `json:"revisao" doc:"As vencidas que entrariam em aberto, da mais antiga à mais nova"`
	FormasNovas []string         `json:"formas_sem_par" doc:"Formas de pagamento do GestãoClick sem correspondência pelo nome (usam a forma padrão)"`
	PlanosNovos []string         `json:"planos_sem_par" doc:"Contas do plano do GestãoClick sem correspondência pelo nome (usam a conta padrão)"`
}

type PreviaGC struct {
	ID           *uuid.UUID        `json:"id,omitempty" required:"false" doc:"Id desta prévia"`
	Status       string            `json:"status" enum:"nenhuma,lendo,pronta,falhou,vencida" doc:"lendo: ainda em processamento, consulte novamente; vencida: há mais de 24 horas, solicite novamente; nenhuma: não há prévia salva"`
	LidaEm       *time.Time        `json:"lida_em,omitempty" required:"false" doc:"Quando o GestãoClick foi lido"`
	Mensagem     string            `json:"mensagem" doc:"Por que a leitura falhou"`
	Progresso    []ProgressoGC     `json:"progresso" doc:"Quanto de cada recurso já foi lido"`
	Escolha      *ExecucaoGCInput  `json:"escolha,omitempty" required:"false" doc:"O que foi pedido nesta prévia"`
	Recursos     []PreviaRecursoGC `json:"recursos"`
	Problemas    []ProblemaGC      `json:"problemas" doc:"Dados que merecem conferência; a tela baixa a lista"`
	Contas       *ContasPreviaGC   `json:"contas,omitempty" required:"false"`
	LojasSemMapa []LojaGC          `json:"lojas_sem_mapa" doc:"Lojas do GestãoClick não vinculadas a uma loja do Nitrous (não são migradas)"`
	Avisos       []string          `json:"avisos"`
	Impedimentos []ImpedimentoGC   `json:"impedimentos" doc:"Cadastros que faltam no Nitrous: enquanto houver, a migração das contas em aberto não começa"`
	// EstoqueIgnorado: só com o estoque escolhido
	EstoqueIgnorado []SaldoIgnoradoGC `json:"estoque_ignorado" doc:"Saldos que não serão lançados porque o produto já teve movimento no Nitrous na loja"`
}

// SaldoIgnoradoGC é um saldo que a migração não vai lançar: o produto já teve movimento no Nitrous naquela loja.
type SaldoIgnoradoGC struct {
	LojaNome   string     `json:"loja_nome" doc:"Loja do Nitrous"`
	ItemID     uuid.UUID  `json:"item_id"`
	Ref        string     `json:"ref" doc:"Nome do produto (e a variação)"`
	Codigo     string     `json:"codigo,omitempty" required:"false"`
	FotoID     *uuid.UUID `json:"foto_id,omitempty" required:"false"`
	Quantidade string     `json:"quantidade" doc:"Saldo no GestãoClick, que não será lançado"`
}

type saldoLido struct {
	u unidadeGC
	e gc.EstoqueItem
}

// estoqueIgnorado diz, ANTES de importar, quais saldos procEstoque deixaria de lançar porque o produto já foi movimentado na loja
// (a mesma conferência da execução). Produto que ainda não foi importado não tem movimento para olhar.
func (s *Service) estoqueIgnorado(ctx context.Context, r *rodada, saldos []saldoLido) ([]SaldoIgnoradoGC, error) {
	out := []SaldoIgnoradoGC{}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := db.Prazo(ctx, tx, prazoMigracao, prazoMigracao); err != nil {
			return err
		}
		nomes := map[uuid.UUID]string{}
		for _, x := range saldos {
			pai, achou, err := r.idDe(ctx, tx, "produtos", x.e.ProdutoID.S())
			if err != nil {
				return err
			}
			if !achou {
				continue
			}
			item, err := itemDaVariacao(ctx, tx, pai, x.e.Variacao.S())
			if _, semVariacao := apperr.As(err); semVariacao {
				continue // a execução recusa esta linha com o motivo próprio
			} else if err != nil {
				return err
			}
			jaMigrado, movimentado, _, err := situacaoDoSaldo(ctx, tx, item, x.u.loja)
			if err != nil {
				return err
			}
			if jaMigrado || !movimentado {
				continue
			}
			if _, ok := nomes[x.u.loja]; !ok {
				if nomes[x.u.loja], _, err = db.NomeDe(ctx, tx, "lojas", x.u.loja); err != nil {
					return err
				}
			}
			i := SaldoIgnoradoGC{LojaNome: nomes[x.u.loja], ItemID: item, Ref: x.e.Nome.S(), Quantidade: decAPI(x.e.Estoque).String()}
			if x.e.Variacao != "" {
				i.Ref += " - " + x.e.Variacao.S()
			}
			if err := tx.QueryRow(ctx, `SELECT coalesce(codigo, '') FROM itens WHERE id = $1`, item).Scan(&i.Codigo); err != nil {
				return err
			}
			out = append(out, i)
		}
		return anexo.PreencherFotos(ctx, tx, out, func(i *SaldoIgnoradoGC) (uuid.UUID, **uuid.UUID) { return i.ItemID, &i.FotoID })
	})
	sort.SliceStable(out, func(i, j int) bool { return out[i].LojaNome+out[i].Ref < out[j].LojaNome+out[j].Ref })
	return out, err
}

type cadastroRepetido struct {
	id, nome string
	ativo    bool
	limite   *decimal.Decimal // nil = sem limite
}

// detalheDaJuncao diz, sem nomes, o que os cadastros com o mesmo documento vão virar (as regras de cadastros.FundirTx).
func detalheDaJuncao(recurso string, g []cadastroRepetido) string {
	limite := func(v *decimal.Decimal) string {
		if v == nil {
			return "sem limite"
		}
		return "limite " + v.StringFixed(2)
	}
	algumAtivo := slices.ContainsFunc(g, func(x cadastroRepetido) bool { return x.ativo })
	var menor *decimal.Decimal
	partes := make([]string, 0, len(g))
	for _, x := range g {
		s := "id " + x.id + " (" + map[bool]string{true: "ativo", false: "inativo"}[x.ativo]
		if recurso == "clientes" {
			s += ", " + limite(x.limite)
		}
		partes = append(partes, s+")")
		if x.ativo == algumAtivo && x.limite != nil && (menor == nil || x.limite.LessThan(*menor)) {
			menor = x.limite
		}
	}
	s := "Cadastros unificados: " + strings.Join(partes, "; ") + ". "
	if algumAtivo {
		s += "Situação: ativo"
	} else {
		s += "Situação: inativo"
	}
	if recurso == "clientes" {
		s += ", com " + limite(menor)
	}
	return s + "."
}

// MascararPrevia tira os nomes de pessoas da prévia (agentes e IA só precisam do id e do código): é a mesma máscara da conferência.
func MascararPrevia(p PreviaGC) PreviaGC {
	pessoa := map[string]bool{"sem_documento": true, "documento_repetido": true}
	p.Problemas = slices.Clone(p.Problemas)
	for i := range p.Problemas {
		if pessoa[p.Problemas[i].Tipo] {
			p.Problemas[i].Ref = mascararNome(p.Problemas[i].Ref)
		}
	}
	if p.Contas != nil {
		c := *p.Contas
		c.Revisao = slices.Clone(c.Revisao)
		for i := range c.Revisao {
			c.Revisao[i].Pessoa = mascararNome(c.Revisao[i].Pessoa)
			c.Revisao[i].Ref, _, _ = strings.Cut(c.Revisao[i].Ref, " ") // só o número: a descrição pode trazer nomes
		}
		p.Contas = &c
	}
	p.Recursos = slices.Clone(p.Recursos)
	for i := range p.Recursos {
		p.Recursos[i].Erros = slices.Clone(p.Recursos[i].Erros)
		for j, e := range p.Recursos[i].Erros {
			switch p.Recursos[i].Recurso {
			case "clientes", "fornecedores", "transportadoras", "funcionarios":
				p.Recursos[i].Erros[j].Ref = mascararNome(e.Ref)
			case "contas_receber", "contas_pagar":
				p.Recursos[i].Erros[j].Ref, _, _ = strings.Cut(e.Ref, " ") // só o número: o resto pode trazer nomes
			}
		}
	}
	return p
}

// lerUnidades junta os registros de todas as unidades do recurso; cada um sabe a loja de onde veio. semAcesso: alguma unidade
// não está liberada para os tokens. aposPagina (opcional) recebe quanto já foi lido e o total que a paginação informa.
func lerUnidades(ctx context.Context, cli *gc.Cliente, d defRecurso, us []unidadeGC, fn func(u unidadeGC, raw json.RawMessage), aposPagina ...func(lidos, total int) error) (semAcesso bool, err error) {
	lidos, total := 0, 0
	for _, u := range us {
		primeira := true
		sem, err := lerPaginas(ctx, cli, d, u, func(pg gc.Pagina) error {
			for _, raw := range pg.Itens {
				fn(u, raw)
			}
			if primeira {
				primeira = false
				total += max(int(pg.Meta.TotalRegistros), len(pg.Itens))
			}
			lidos += len(pg.Itens)
			for _, f := range aposPagina {
				if err := f(lidos, total); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			return semAcesso, err
		}
		semAcesso = semAcesso || sem
	}
	return semAcesso, nil
}

// passoDaPrevia recebe o andamento da leitura de um recurso; o erro que devolver para a prévia.
type passoDaPrevia func(recurso string, lidos, total int, fim bool) error

// calcularPrevia conta o que há no GestãoClick e roda a primeira página de cada recurso numa transação desfeita no fim: mostra o
// que entraria, o que atualizaria e o que tem erro, sem gravar nada (a numeração é simulada, como na prévia da planilha).
func (s *Service) calcularPrevia(ctx context.Context, in ExecucaoGCInput, passo passoDaPrevia) (PreviaGC, error) {
	cli, err := s.cliente(ctx, 0)
	if err != nil {
		return PreviaGC{}, err
	}
	out := PreviaGC{Recursos: []PreviaRecursoGC{}, Problemas: []ProblemaGC{}, LojasSemMapa: []LojaGC{}, Avisos: []string{}}
	lojas, err := cli.Lojas(ctx)
	if err != nil {
		return out, apperr.Conflict(mensagemGC(err))
	}
	nomes := map[string]string{}
	for _, l := range lojas {
		nomes[l.ID.S()] = l.Nome.S()
		if _, ok := in.MapaLojas[l.ID.S()]; !ok {
			out.LojasSemMapa = append(out.LojasSemMapa, LojaGC{ID: l.ID.S(), Nome: l.Nome.S()})
		}
	}
	defs := recursosEmOrdem(in.Recursos)
	for _, d := range defs {
		if d.Chave == "clientes" || d.Chave == "fornecedores" || d.Chave == "transportadoras" {
			if err := s.cad.GarantirConfig(ctx); err != nil {
				return out, err
			}
			break
		}
	}
	out.Avisos = avisosDaPrevia(defs)
	pr := authctx.Atual(ctx)
	r := s.novaRodada(uuid.Nil, in.Opcoes, in.MapaLojas, pr.LojaID)
	if contemRecurso(defs, "produtos") {
		if r.unidadeDe, err = unidadesDoEstoque(ctx, cli, in.Opcoes, in.MapaLojas); err != nil {
			return out, apperr.Conflict(mensagemGC(err))
		}
	}
	totais := map[string]int{}
	opcoesContas, antes, err := s.comJaPagas(ctx, in.Opcoes)
	if err != nil {
		return out, err
	}
	contas := contasEmLeitura{opcoes: opcoesContas, lojas: nomes, hoje: br.Hoje(), jaPagas: antes}
	for _, d := range defs {
		err := s.analisarRecurso(ctx, cli, d, in, r, &out, &contas, totais, func(lidos, total int) error { return passo(d.Chave, lidos, total, false) })
		if err == nil {
			err = passo(d.Chave, totais[d.Chave], totais[d.Chave], true)
		}
		if errors.Is(err, errPreviaTrocada) {
			return out, err
		}
		if err != nil {
			return out, apperr.Conflict(mensagemGC(err))
		}
	}
	sctx := db.ComSimulacao(ctx)
	hoje := time.Now()
	err = s.db.Tx(sctx, func(tx pgx.Tx) error {
		if err := db.Prazo(sctx, tx, prazoMigracao, prazoMigracao); err != nil { // a prévia busca cada página na API de fora com a transação aberta
			return err
		}
		for _, d := range defs {
			pv := PreviaRecursoGC{Recurso: d.Chave, Titulo: d.Titulo, Total: totais[d.Chave], Erros: []ErroGC{}}
			if err := tx.QueryRow(sctx, `SELECT count(*) FROM migracao_gc_ids WHERE recurso = $1`, d.Chave).Scan(&pv.JaMigrados); err != nil {
				return err
			}
			us := d.unidades(in.Opcoes, in.MapaLojas, hoje)
			if d.semTx || len(us) == 0 {
				out.Recursos = append(out.Recursos, pv)
				continue
			}
			u := us[0]
			pg, err := cli.Listar(sctx, d.caminho, u.q, 1, gc.LimitePagina)
			if err != nil {
				if !errors.Is(err, gc.ErrPermissao) && !errors.Is(err, gc.ErrNaoEncontrado) {
					return apperr.Conflict(mensagemGC(err))
				}
				pv.ComErro++
				pv.Erros = append(pv.Erros, ErroGC{Recurso: d.Chave, LojaGC: u.lojaGC, Mensagem: mensagemGC(err)})
				out.Recursos = append(out.Recursos, pv)
				continue
			}
			c, erros, err := r.processarPagina(ctxLoja(sctx, u.loja), tx, d, u, pg.Itens)
			if err != nil {
				return err
			}
			pv.Amostra, pv.Criar, pv.Atualizar, pv.Ignorar, pv.Aguardam, pv.ComErro = c.lidos, c.criados+c.historico, c.atualizados, c.ignorados, c.aguardam, c.erros-c.aguardam
			for _, e := range erros {
				if len(pv.Erros) < 50 && e.Campo != avisoErro && !strings.Contains(e.Mensagem, "ainda não migrado") {
					pv.Erros = append(pv.Erros, e)
				}
			}
			out.Recursos = append(out.Recursos, pv)
		}
		return errDesfazer
	})
	if err != nil && !errors.Is(err, errDesfazer) {
		return out, err
	}
	sort.SliceStable(out.Problemas, func(i, j int) bool { return out.Problemas[i].Tipo < out.Problemas[j].Tipo })
	return out, nil
}

func avisosDaPrevia(defs []defRecurso) []string {
	out := []string{}
	if slices.ContainsFunc(defs, func(d defRecurso) bool { return d.Grupo == "historico" }) {
		out = append(out, "O histórico (vendas, compras, notas e financeiro quitado) é somente para consulta: não movimenta estoque, não gera lançamentos financeiros e não emite nota fiscal.")
	}
	if slices.ContainsFunc(defs, func(d defRecurso) bool { return d.Chave == "nfe" || d.Chave == "nfce" || d.Chave == "notas_entrada" }) {
		out = append(out, "A API do GestãoClick não fornece o XML das notas. Exporte os XMLs pelo GestãoClick e importe em Compras › Importar XML: os arquivos são vinculados ao histórico pela chave de acesso.")
	}
	if slices.ContainsFunc(defs, func(d defRecurso) bool { return d.Grupo == "contas" }) {
		out = append(out, "Nenhuma mensagem, cobrança ou aviso é enviado pela migração, nem para as contas lançadas em aberto.")
	}
	return out
}

// analisarRecurso lê o recurso inteiro: conta os ids diferentes, junta os problemas dos dados e as contas por idade.
func (s *Service) analisarRecurso(ctx context.Context, cli *gc.Cliente, d defRecurso, in ExecucaoGCInput, r *rodada, out *PreviaGC, contas *contasEmLeitura, totais map[string]int, lendo func(lidos, total int) error) error {
	us := d.unidades(in.Opcoes, in.MapaLojas, time.Now())
	vistos := map[string]bool{}
	var processar func(u unidadeGC, raw json.RawMessage)
	problema := func(tipo, titulo, loja, ext, ref, detalhe string) {
		out.Problemas = append(out.Problemas, ProblemaGC{Tipo: tipo, Titulo: titulo, LojaGC: loja, ExternoID: ext, Ref: ref, Detalhe: detalhe})
	}
	var fim func()
	saldos := []saldoLido{}
	// sem nada a analisar registro a registro (histórico, categorias, serviços…), o total da paginação basta: ler tudo levaria
	// centenas de requisições dentro de um pedido só
	switch d.Chave {
	case "clientes", "fornecedores", "transportadoras":
		docs := map[string][]cadastroRepetido{}
		processar = func(u unidadeGC, raw json.RawMessage) {
			var p gc.Pessoa
			if gc.Decodificar(raw, &p) != nil {
				return
			}
			nome := p.Nome.S()
			if nome == "" {
				nome = p.RazaoSocial.S()
			}
			doc := br.Doc(p.CNPJ.S())
			if doc == "" {
				doc = br.Doc(p.CPF.S())
			}
			if doc == "" {
				problema("sem_documento", "Sem CPF ou CNPJ", "", p.ID.S(), nome, d.Titulo)
				return
			}
			x := cadastroRepetido{id: p.ID.S(), nome: nome, ativo: p.Ativo == "" || p.Ativo.Bool()}
			if v := decAPI(p.LimiteCredito); d.Chave == "clientes" && v.IsPositive() {
				x.limite = &v
			}
			docs[doc] = append(docs[doc], x)
		}
		fim = func() {
			for _, k := range slices.Sorted(maps.Keys(docs)) {
				if g := docs[k]; len(g) > 1 {
					final := detalheDaJuncao(d.Chave, g)
					for _, x := range g {
						problema("documento_repetido", "CPF ou CNPJ repetido", "", x.id, x.nome, final)
					}
				}
			}
		}
	case recursoFotos:
		n, err := contarFotos(ctx, cli, d, us)
		totais[d.Chave] = n
		return err
	case "produtos":
		barras, codigos := map[string][]ProblemaGC{}, map[string][]ProblemaGC{}
		processar = func(u unidadeGC, raw json.RawMessage) {
			var p gc.Produto
			if gc.Decodificar(raw, &p) != nil || vistos[p.ID.S()] {
				return
			}
			nome, id := p.Nome.S(), p.ID.S()
			if br.Digits(p.Fiscal.NCM.S()) == "" {
				problema("sem_ncm", "Produto sem NCM", u.lojaGC, id, nome, "Obrigatório para emitir nota fiscal")
			}
			venda, custo := decAPI(p.ValorVenda), decAPI(p.ValorCusto)
			switch {
			case !venda.IsPositive():
				problema("sem_preco", "Produto sem preço de venda", u.lojaGC, id, nome, "")
			case custo.IsPositive() && venda.LessThan(custo):
				problema("preco_abaixo_custo", "Preço abaixo do custo", u.lojaGC, id, nome, fmt.Sprintf("Venda %s, custo %s", venda.StringFixed(2), custo.StringFixed(2)))
			}
			if b := strings.TrimSpace(p.CodigoBarra.S()); b != "" && !strings.EqualFold(b, "SEM GTIN") {
				barras[b] = append(barras[b], ProblemaGC{LojaGC: u.lojaGC, ExternoID: id, Ref: nome})
			}
			if c := strings.TrimSpace(p.CodigoInterno.S()); c != "" {
				codigos[c] = append(codigos[c], ProblemaGC{LojaGC: u.lojaGC, ExternoID: id, Ref: nome})
			}
			if p.SiglaUnidade == "" && p.Unidade == "" && r.unidadeDe[id] == "" {
				problema("sem_unidade", "Sem unidade no GestãoClick", u.lojaGC, id, nome, "Será importado com a unidade padrão")
			}
		}
		fim = func() {
			repetidos := func(tipo, titulo, rotulo string, m map[string][]ProblemaGC) {
				for _, k := range slices.Sorted(maps.Keys(m)) {
					if g := m[k]; len(g) > 1 {
						for _, x := range g {
							problema(tipo, titulo, x.LojaGC, x.ExternoID, x.Ref, fmt.Sprintf("%s %s em %d produtos", rotulo, k, len(g)))
						}
					}
				}
			}
			repetidos("codigo_barras_repetido", "Código de barras repetido", "Código de barras", barras)
			repetidos("codigo_repetido", "Código interno repetido", "Código", codigos)
		}
	case "estoque":
		processar = func(u unidadeGC, raw json.RawMessage) {
			var e gc.EstoqueItem
			if gc.Decodificar(raw, &e) != nil {
				return
			}
			if decAPI(e.Estoque).IsPositive() {
				saldos = append(saldos, saldoLido{u, e})
			}
			if q := decAPI(e.Estoque); q.IsNegative() {
				nome := e.Nome.S()
				if e.Variacao != "" {
					nome += " - " + e.Variacao.S()
				}
				problema("saldo_negativo", "Saldo negativo (não lançado)", u.lojaGC, e.ProdutoID.S(), nome, "Saldo "+q.String()+": faça a contagem do produto")
			}
		}
	case "contas_receber", "contas_pagar":
		processar = func(u unidadeGC, raw json.RawMessage) { contas.somar(d.Chave, u, raw) }
	}
	if processar == nil {
		for _, u := range us {
			n, _, err := totalGC(ctx, cli, d, u)
			if err != nil {
				return err
			}
			totais[d.Chave] += n
		}
		return nil
	}
	_, err := lerUnidades(ctx, cli, d, us, func(u unidadeGC, raw json.RawMessage) {
		processar(u, raw)
		if ext := d.externo(raw, u); ext != "" {
			vistos[ext] = true
		}
	}, lendo)
	if err != nil {
		return err
	}
	if fim != nil {
		fim()
	}
	totais[d.Chave] = len(vistos)
	if d.Chave == "estoque" {
		ignorados, err := s.estoqueIgnorado(ctx, r, saldos)
		out.EstoqueIgnorado = ignorados
		return err
	}
	if d.Grupo == "contas" {
		return s.completarContas(ctx, contas, out)
	}
	return nil
}

// ---------- Contas por idade ----------

var faixasContas = []string{"a_vencer", "ate_30", "de_31_a_90", "de_91_a_365", "mais_de_1_ano"}

func faixaDe(dias int) int {
	switch {
	case dias <= 0:
		return 0
	case dias <= 30:
		return 1
	case dias <= 90:
		return 2
	case dias <= 365:
		return 3
	}
	return 4
}

type somaContas struct {
	n     [5]int
	v     [5]decimal.Decimal
	entra int
	ve    decimal.Decimal
	hist  int
	vh    decimal.Decimal
}

type contasEmLeitura struct {
	opcoes        OpcoesGC
	lojas         map[string]string
	hoje          string
	jaPagas       map[string]bool        // marcadas numa migração anterior: saem da revisão
	somas         map[string]*somaContas // recurso|loja
	revisao       []ContaRevisaoGC
	formas        map[string]map[string]bool // tipo → nome
	planos        map[string]map[string]bool
	vistasNaConta map[string]bool
	zeradas       map[string]bool // contas de valor zero: não entram, e a prévia diz quantas são
}

func diasEntre(de, ate string) int {
	a, ok1 := br.DataISO(de)
	b, ok2 := br.DataISO(ate)
	if !ok1 || !ok2 {
		return 0
	}
	return int(b.Sub(a).Hours() / 24)
}

func (c *contasEmLeitura) somar(recurso string, u unidadeGC, raw json.RawMessage) {
	x, err := lerConta(raw)
	if err == nil && !x.l.Liquidado.Bool() && x.valor == "" {
		if c.zeradas == nil {
			c.zeradas = map[string]bool{}
		}
		c.zeradas[recurso+x.l.ID.S()] = true
	}
	if err != nil || x.l.Liquidado.Bool() || x.valor == "" || x.venc == "" {
		return
	}
	if c.somas == nil {
		c.somas, c.formas, c.planos, c.vistasNaConta = map[string]*somaContas{}, map[string]map[string]bool{}, map[string]map[string]bool{}, map[string]bool{}
	}
	ext := x.l.ID.S()
	if ext == "" || c.vistasNaConta[recurso+ext] {
		return
	}
	c.vistasNaConta[recurso+ext] = true
	k := recurso + "|" + u.lojaGC
	s := c.somas[k]
	if s == nil {
		s = &somaContas{}
		c.somas[k] = s
	}
	v := decimal.RequireFromString(x.valor)
	dias := diasEntre(x.venc, c.hoje)
	f := faixaDe(dias)
	s.n[f]++
	s.v[f] = s.v[f].Add(v)
	if foraDasAbertas(c.opcoes, ext, x.venc) != "" {
		s.hist++
		s.vh = s.vh.Add(v)
		if !slices.Contains(c.opcoes.ContasDesmarcadas, ext) {
			return
		}
	} else {
		s.entra++
		s.ve = s.ve.Add(v)
	}
	tipo := strings.TrimPrefix(recurso, "contas_")
	if x.nomeFormaPgto != "" {
		if c.formas[tipo] == nil {
			c.formas[tipo] = map[string]bool{}
		}
		c.formas[tipo][x.nomeFormaPgto] = true
	}
	if x.nomePlano != "" {
		if c.planos[tipo] == nil {
			c.planos[tipo] = map[string]bool{}
		}
		c.planos[tipo][x.nomePlano] = true
	}
	// vencida dentro do corte (inclusive a já desmarcada, para a tela continuar mostrando a caixa dela)
	if dias > 0 && x.venc >= corteDe(c.opcoes, c.hoje) && !c.jaPagas[ext] {
		c.revisao = append(c.revisao, ContaRevisaoGC{ExternoID: ext, Recurso: recurso, LojaGC: u.lojaGC, Ref: x.ref, Pessoa: x.parte, Vencimento: x.venc, Valor: x.valor, DiasAtraso: dias})
	}
}

func mustData(s string) time.Time {
	d, _ := br.DataISO(s)
	return d
}

// completarContas monta o resumo, a revisão e os nomes sem correspondência no que já foi lido.
func (s *Service) completarContas(ctx context.Context, c *contasEmLeitura, out *PreviaGC) error {
	res := &ContasPreviaGC{Desde: corteDe(c.opcoes, c.hoje), Resumo: []ResumoContasGC{}, Revisao: []ContaRevisaoGC{}, FormasNovas: []string{}, PlanosNovos: []string{}}
	for _, k := range slices.Sorted(maps.Keys(c.somas)) {
		recurso, loja, _ := strings.Cut(k, "|")
		x := c.somas[k]
		r := ResumoContasGC{Recurso: recurso, LojaGC: loja, LojaNome: c.lojas[loja], Faixas: []FaixaContasGC{},
			Entram: x.entra, ValorEntram: x.ve.StringFixed(2), SoHistorico: x.hist, ValorHistorico: x.vh.StringFixed(2)}
		for i, f := range faixasContas {
			r.Faixas = append(r.Faixas, FaixaContasGC{Faixa: f, Quantidade: x.n[i], Valor: x.v[i].StringFixed(2)})
		}
		res.Resumo = append(res.Resumo, r)
	}
	res.Revisao = append(res.Revisao, c.revisao...)
	sort.SliceStable(res.Revisao, func(i, j int) bool { return res.Revisao[i].Vencimento < res.Revisao[j].Vencimento })
	// nomes sem correspondência no Nitrous
	r := s.novaRodada(uuid.Nil, c.opcoes, nil, uuid.Nil)
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		for _, p := range []struct {
			origem map[string]map[string]bool
			planos bool
		}{{c.formas, false}, {c.planos, true}} {
			for _, tipo := range slices.Sorted(maps.Keys(p.origem)) {
				n, err := r.nomesDe(ctx, tx, tipo)
				if err != nil {
					return err
				}
				destino, lista := n.formas, &res.FormasNovas
				if p.planos {
					destino, lista = n.planos, &res.PlanosNovos
				}
				for _, nome := range slices.Sorted(maps.Keys(p.origem[tipo])) {
					if _, ok := destino[br.Normalize(nome)]; !ok && !slices.Contains(*lista, nome) {
						*lista = append(*lista, nome)
					}
				}
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	sort.Strings(res.FormasNovas)
	sort.Strings(res.PlanosNovos)
	out.Contas = res
	if n := len(c.zeradas); n > 0 {
		out.Avisos = append(out.Avisos, fmt.Sprintf("%d conta(s) com valor zero no GestãoClick não serão lançadas.", n))
	}
	return nil
}
