package migracao

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/estoque"
	"nitrous/api/internal/financeiro"
	"nitrous/api/internal/itens"
	gc "nitrous/api/internal/migracao/gestaoclick"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/mensageria"
	"nitrous/api/internal/platform/observ"
	"nitrous/api/internal/platform/storage"
)

// MIG-02: conferência da migração pela API. Para cada recurso migrado compara o total na origem (a paginação do GestãoClick,
// com limite mínimo) com o que existe no Nitrous (conferido pelos services de cada módulo, a partir do mapa de ids), e confere
// valores: saldo de estoque por loja (quantidade e custo), contas a pagar e a receber em aberto (quantidade e valor) e clientes
// ativos. O que não fecha vira uma lista de registros («12 clientes não vieram: motivo») e «Reprocessar só estes» roda a
// execução de novo só para os recursos com diferença, depois de limpar do mapa o que o Nitrous perdeu. Roda no fim de cada
// execução e sob demanda; cada rodada guarda o relatório (PDF e CSV) no armazenamento de arquivos.

// VersaoConferencia identifica as regras da conferência; sobe quando elas mudam, para o relatório dizer com qual foi feita.
const VersaoConferencia = 2

const (
	maxDivergencias = 5000
	loteIDs         = 500
)

type DivergenciaConf struct {
	ExternoID string `json:"externo_id" doc:"id no GestãoClick"`
	Ref       string `json:"ref" doc:"Nome (mascarado nas pessoas) ou código; nunca CPF nem CNPJ"`
	Motivo    string `json:"motivo"`
	Obsoleto  bool   `json:"obsoleto" doc:"Estava no mapa de ids, mas o registro do Nitrous não existe mais; o reprocessamento o remove do mapa e o importa novamente"`
}

type LinhaConferencia struct {
	Recurso      string            `json:"recurso" doc:"Chave do recurso; nas conferências de valor, a chave da conferência (ex.: estoque_qtd:10)"`
	Titulo       string            `json:"titulo"`
	Tipo         string            `json:"tipo" enum:"contagem,valor"`
	Origem       string            `json:"origem" doc:"No GestãoClick"`
	Destino      string            `json:"destino" doc:"No Nitrous"`
	Diferenca    string            `json:"diferenca" doc:"Origem (sem os ignorados) menos Nitrous"`
	Erros        int               `json:"erros" doc:"Registros que deram erro na execução"`
	Ignorados    int               `json:"ignorados" doc:"Registros da origem sem nada a migrar (saldo zero, conta já quitada, grupo sem nome)"`
	Estado       string            `json:"estado" enum:"ok,diferenca,nao_conferido"`
	Observacao   string            `json:"observacao"`
	Divergencias []DivergenciaConf `json:"divergencias"`
}

type Conferencia struct {
	ID            uuid.UUID          `json:"id"`
	ExecucaoID    uuid.UUID          `json:"execucao_id"`
	Versao        int                `json:"versao" doc:"Versão das regras da conferência"`
	Automatica    bool               `json:"automatica" doc:"Executada automaticamente ao fim da execução"`
	Leve          bool               `json:"leve" doc:"Apenas contagens (sem ler toda a origem, sem valores nem lista completa); «Conferir agora» faz a conferência completa"`
	Estado        string             `json:"estado" enum:"ok,diferenca"`
	Diferencas    int                `json:"diferencas" doc:"Linhas que não fecham"`
	TemRelatorio  bool               `json:"tem_relatorio"`
	CriadoPorNome string             `json:"criado_por_nome"`
	CriadoEm      time.Time          `json:"criado_em"`
	Linhas        []LinhaConferencia `json:"linhas"`
}

type ConferirInput struct {
	ExecucaoID *uuid.UUID `json:"execucao_id,omitempty" required:"false" doc:"Vazio: a última execução concluída"`
}

// ConfigurarConferencia liga o que a conferência usa além dos cadastros: o armazenamento dos relatórios e o estoque.
func (s *Service) ConfigurarConferencia(st storage.Storage, est *estoque.Service) {
	s.st, s.est = st, est
}

// ---------- Leitura da origem ----------

type regFonte struct {
	ext, ref string
	ativo    bool
	migravel bool // false = nada a migrar (ignorado de propósito)
	loja     string
	produto  string
	qtd      decimal.Decimal
	custo    decimal.Decimal
	valor    decimal.Decimal
}

// totalOrigem soma o total de cada unidade do recurso (leitura de 1 registro; veja totalGC). parcial diz que os tokens não alcançam
// alguma unidade: o recurso fica «não conferido» em vez de reprovar.
func totalOrigem(ctx context.Context, cli *gc.Cliente, d defRecurso, x ExecucaoGC) (total int, parcial bool, err error) {
	if d.lojaALoja { // o mesmo produto nas duas lojas conta uma vez
		return contarDistintos(ctx, cli, d, x.Opcoes, x.MapaLojas)
	}
	for _, u := range d.unidades(x.Opcoes, x.MapaLojas, time.Now()) {
		t, sem, err := totalGC(ctx, cli, d, u)
		if err != nil {
			return 0, parcial, err
		}
		parcial, total = parcial || sem, total+t
	}
	return total, parcial, nil
}

// lerFonte lê o recurso inteiro e devolve os registros já interpretados (o que a conferência precisa de cada tipo).
func lerFonte(ctx context.Context, cli *gc.Cliente, d defRecurso, x ExecucaoGC) ([]regFonte, bool, error) {
	out := []regFonte{}
	vistos := map[string]bool{}
	parcial := false
	for _, u := range d.unidades(x.Opcoes, x.MapaLojas, time.Now()) {
		sem, err := lerPaginas(ctx, cli, d, u, func(pg gc.Pagina) error {
			for _, raw := range pg.Itens {
				if r, ok := interpretar(d, u, raw, vistos, x.Opcoes); ok {
					out = append(out, r)
				}
			}
			return nil
		})
		if err != nil {
			return nil, parcial, err
		}
		parcial = parcial || sem
	}
	return out, parcial, nil
}

// interpretar lê um registro cru da origem no que a conferência precisa (nome mascarado, ativo, saldo, valor).
func interpretar(d defRecurso, u unidadeGC, raw json.RawMessage, vistos map[string]bool, o OpcoesGC) (regFonte, bool) {
	{
		ext := d.externo(raw, u)
		if ext == "" || vistos[ext] {
			return regFonte{}, false
		}
		vistos[ext] = true
		r := regFonte{ext: ext, ref: ext, ativo: true, migravel: true, loja: u.lojaGC}
		switch d.Chave {
		case "clientes", "fornecedores", "transportadoras":
			var p gc.Pessoa
			if err := gc.Decodificar(raw, &p); err == nil {
				nome := p.Nome.S()
				if nome == "" {
					nome = p.RazaoSocial.S()
				}
				r.ref = mascararNome(nome)
				r.ativo = p.Ativo == "" || p.Ativo.Bool()
			}
		case "funcionarios":
			var f gc.Funcionario
			if err := gc.Decodificar(raw, &f); err == nil {
				r.ref = mascararNome(f.Nome.S())
			}
		case "categorias":
			var g gc.Grupo
			if err := gc.Decodificar(raw, &g); err == nil {
				r.ref, r.migravel = g.Nome.S(), g.Nome != ""
			}
		case "produtos", "servicos":
			var p struct {
				Nome gc.Txt `json:"nome"`
			}
			if err := gc.Decodificar(raw, &p); err == nil && p.Nome != "" {
				r.ref = p.Nome.S()
			}
		case "estoque":
			var e gc.EstoqueItem
			if err := gc.Decodificar(raw, &e); err == nil {
				r.produto, r.qtd, r.custo = e.ProdutoID.S(), decAPI(e.Estoque), decAPI(e.ValorCusto)
				r.ref = e.Nome.S()
				if e.Variacao != "" {
					r.ref += " - " + e.Variacao.S()
				}
				r.migravel = r.qtd.IsPositive() // zero não há o que lançar; negativo não entra (vai para o relatório)
			}
		case "contas_receber", "contas_pagar":
			var l gc.Lancamento
			if err := gc.Decodificar(raw, &l); err == nil {
				r.valor = decAPI(l.ValorTotal)
				if r.valor.IsZero() {
					r.valor = decAPI(l.Valor)
				}
				r.ref = "GC " + l.Codigo.S()
				// a antiga e a desmarcada ficam só no histórico: não entram no saldo que a conferência compara
				r.migravel = !l.Liquidado.Bool() && r.valor.IsPositive() && foraDasAbertas(o, l.ID.S(), dataAPI(l.DataVencimento)) == ""
			}
		}
		return r, true
	}
}

// mascararNome deixa só o começo de cada palavra: «Ana Ribeiro» vira «An*** Ri***». É o que sai nos relatórios de divergência.
func mascararNome(nome string) string {
	pal := strings.Fields(nome)
	for i, p := range pal {
		r := []rune(p)
		if len(r) > 2 {
			pal[i] = string(r[:2]) + "***"
		}
	}
	return strings.Join(pal, " ")
}

// ---------- Leitura do destino (pelos services) ----------

type destino struct {
	existe map[uuid.UUID]bool // nitrous_id → existe
	ativo  map[uuid.UUID]bool
	contas map[uuid.UUID]financeiro.ContaConferida // só nas contas a pagar e a receber
}

func (s *Service) mapaDe(ctx context.Context, recurso string) (map[string]uuid.UUID, error) {
	out := map[string]uuid.UUID{}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT externo_id, nitrous_id FROM migracao_gc_ids WHERE recurso = $1`, recurso)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var e string
			var id uuid.UUID
			if err := rows.Scan(&e, &id); err != nil {
				return err
			}
			out[e] = id
		}
		return rows.Err()
	})
	return out, err
}

func lotes(ids []uuid.UUID) [][]uuid.UUID {
	var out [][]uuid.UUID
	for len(ids) > 0 {
		n := min(loteIDs, len(ids))
		out, ids = append(out, ids[:n]), ids[n:]
	}
	return out
}

func idsDoMapa(m map[string]uuid.UUID) []uuid.UUID {
	seen := map[uuid.UUID]bool{}
	out := []uuid.UUID{}
	for _, id := range m {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].String() < out[j].String() })
	return out
}

// destinoDe confere, pelo service do módulo dono do cadastro, quais ids do mapa ainda existem. Recursos sem service próprio
// (estoque, histórico) não passam por aqui.
func (s *Service) destinoDe(ctx context.Context, chave string, ids []uuid.UUID) (destino, error) {
	d := destino{existe: map[uuid.UUID]bool{}, ativo: map[uuid.UUID]bool{}}
	switch chave {
	case "clientes", "fornecedores", "transportadoras":
		papel := map[string]cadastros.Papel{"clientes": cadastros.Cliente, "fornecedores": cadastros.Fornecedor, "transportadoras": cadastros.Transportadora}[chave]
		for _, l := range lotes(ids) {
			itensL, _, err := s.cad.Listar(ctx, papel, cadastros.Filtro{IDs: l, PerPage: loteIDs})
			if err != nil {
				return d, err
			}
			for _, p := range itensL {
				d.existe[p.ID], d.ativo[p.ID] = true, p.Ativo
			}
		}
	case "funcionarios":
		for _, l := range lotes(ids) {
			itensL, _, err := s.cad.ListarFuncionarios(ctx, cadastros.Filtro{IDs: l, PerPage: loteIDs}, "", "")
			if err != nil {
				return d, err
			}
			for _, f := range itensL {
				d.existe[f.ID] = true
			}
		}
	case "contas_receber", "contas_pagar":
		cs, err := s.fin.ConferirContas(ctx, map[string]string{"contas_receber": "receber", "contas_pagar": "pagar"}[chave], ids)
		if err != nil {
			return d, err
		}
		d.contas = cs
		for id := range cs {
			d.existe[id] = true
		}
	case "produtos", "servicos":
		tipo := itens.Produto
		if chave == "servicos" {
			tipo = itens.Servico
		}
		for _, l := range lotes(ids) {
			itensL, _, err := s.it.Listar(ctx, tipo, itens.Filtro{IDs: l, PerPage: loteIDs})
			if err != nil {
				return d, err
			}
			for _, p := range itensL {
				d.existe[p.ID], d.ativo[p.ID] = true, p.Ativo
			}
		}
	case "categorias":
		gs, err := s.it.ListarGrupos(ctx, "")
		if err != nil {
			return d, err
		}
		for _, g := range gs {
			d.existe[g.ID], d.ativo[g.ID] = true, true
		}
	default:
		return d, fmt.Errorf("conferência: recurso sem service de conferência: %s", chave)
	}
	return d, nil
}

// ---------- Conferir ----------

type contexto struct {
	cli    *gc.Cliente
	x      ExecucaoGC
	erros  map[string]map[string]string // recurso → id externo → mensagem
	lojas  map[string]string            // id da loja no GestãoClick → nome
	contas map[string]map[uuid.UUID]financeiro.ContaConferida
	linhas []LinhaConferencia
	leve   bool // só contagens (a automática do fim da execução)
}

func (c *contexto) add(l LinhaConferencia) {
	if l.Divergencias == nil {
		l.Divergencias = []DivergenciaConf{}
	}
	c.linhas = append(c.linhas, l)
}

func dinheiro(chave string) bool {
	base, _, _ := strings.Cut(chave, ":")
	return strings.HasSuffix(base, "_custo") || strings.HasSuffix(base, "_valor")
}

func fmtNum(chave string, v decimal.Decimal) string {
	if dinheiro(chave) {
		return v.StringFixed(2)
	}
	return v.Round(4).String()
}

func (c *contexto) linhaValor(chave, titulo string, origem, dest decimal.Decimal, obs string, div []DivergenciaConf) {
	dif := origem.Sub(dest)
	estado := "ok"
	if !dif.Round(2).IsZero() {
		estado = "diferenca"
	}
	c.add(LinhaConferencia{Recurso: chave, Titulo: titulo, Tipo: "valor", Origem: fmtNum(chave, origem), Destino: fmtNum(chave, dest), Diferenca: fmtNum(chave, dif),
		Estado: estado, Observacao: obs, Divergencias: cortar(div)})
}

func cortar(d []DivergenciaConf) []DivergenciaConf {
	if len(d) > maxDivergencias {
		return d[:maxDivergencias]
	}
	return d
}

// semPermissao: o usuário não pode ver aquele módulo; a linha fica «não conferida» em vez de derrubar a conferência.
func semPermissao(err error) bool {
	ae, ok := apperr.As(err)
	return ok && ae.Kind == apperr.KindForbidden
}

// Conferir roda a conferência da execução (vazia = a última concluída) e guarda o resultado e o relatório.
func (s *Service) Conferir(ctx context.Context, execID *uuid.UUID) (Conferencia, error) {
	return s.conferir(ctx, execID, false)
}

func (s *Service) conferir(ctx context.Context, execID *uuid.UUID, automatica bool) (Conferencia, error) {
	if err := s.exigirGC(ctx); err != nil {
		return Conferencia{}, err
	}
	var x ExecucaoGC
	c := &contexto{erros: map[string]map[string]string{}, lojas: map[string]string{}, contas: map[string]map[uuid.UUID]financeiro.ContaConferida{}}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var row pgx.Row
		if execID != nil {
			row = tx.QueryRow(ctx, `SELECT `+colsExecucao+` FROM migracao_gc_execucoes WHERE id = $1 AND tipo = 'migracao'`, *execID)
		} else {
			row = tx.QueryRow(ctx, `SELECT `+colsExecucao+` FROM migracao_gc_execucoes WHERE tipo = 'migracao' AND status = 'concluida' ORDER BY created_at DESC LIMIT 1`)
		}
		var err error
		if x, _, err = lerExecucao(row); err == pgx.ErrNoRows {
			if execID == nil {
				return apperr.Conflict("Ainda não há migração concluída para conferir.")
			}
			return apperr.NotFound("Migração")
		} else if err != nil {
			return err
		}
		if x.Status == "pendente" || x.Status == "executando" {
			return apperr.Conflict("A migração ainda está em andamento: aguarde a conclusão para conferir.")
		}
		if automatica && x.Status != "concluida" {
			return apperr.Conflict("A conferência automática ocorre apenas em execuções concluídas.")
		}
		rows, err := tx.Query(ctx, `SELECT recurso, externo_id, mensagem FROM migracao_gc_erros WHERE execucao_id = $1 AND campo <> $2 ORDER BY created_at, id`, x.ID, avisoErro)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var r, e, m string
			if err := rows.Scan(&r, &e, &m); err != nil {
				return err
			}
			if c.erros[r] == nil {
				c.erros[r] = map[string]string{}
			}
			if _, ja := c.erros[r][e]; !ja {
				c.erros[r][e] = m
			}
		}
		if err := rows.Err(); err != nil {
			return err
		}
		con, err := lerConexao(ctx, tx)
		if err != nil {
			return err
		}
		for _, l := range con.LojasGC {
			c.lojas[l.ID] = l.Nome
		}
		return nil
	})
	if err != nil {
		return Conferencia{}, err
	}
	// as contas já marcadas como pagas numa migração anterior também não são esperadas em aberto
	if x.Opcoes, _, err = s.comJaPagas(ctx, x.Opcoes); err != nil {
		return Conferencia{}, err
	}
	c.x, c.leve = x, automatica
	if c.cli, err = s.cliente(ctx, 0); err != nil {
		return Conferencia{}, err
	}
	if err := s.conferirRecursos(ctx, c); err != nil {
		if ae, ok := apperr.As(err); ok {
			return Conferencia{}, ae
		}
		return Conferencia{}, apperr.Conflict(mensagemGC(err))
	}
	return s.guardarConferencia(ctx, c, automatica)
}

// limparMotivo tira e-mail, CPF/CNPJ, telefone e números longos da mensagem de erro antes de ela sair em JSON, MCP, PDF ou CSV
// (a mensagem do service pode repetir o dado que deu erro).
func limparMotivo(msg string) string { return mensageria.Mascarar(observ.Mascarar(msg)) }

func ehIgnoravel(chave string) bool {
	return chave == "categorias" || chave == "estoque" || chave == "contas_receber" || chave == "contas_pagar"
}

func (c *contexto) naoConferidoContagem(d defRecurso, total, nDest int, obs string) {
	c.add(LinhaConferencia{Recurso: d.Chave, Titulo: d.Titulo, Tipo: "contagem", Origem: fmt.Sprint(total), Destino: fmt.Sprint(nDest), Diferenca: "0", Estado: "nao_conferido", Observacao: obs, Erros: len(c.erros[d.Chave])})
}

// conferirRecursos faz as conferências. No modo leve (a automática do fim da execução) só conta: o total da paginação contra o
// que existe no Nitrous, sem ler a origem inteira; no completo (sob demanda) lê a origem uma vez, para separar o que é ignorado
// de propósito, listar os registros que não vieram e conferir os valores.
func (s *Service) conferirRecursos(ctx context.Context, c *contexto) error {
	fontes := map[string][]regFonte{}
	mapas := map[string]map[string]uuid.UUID{}
	defs := recursosEmOrdem(c.x.Recursos)
	for _, d := range defs {
		m, err := s.mapaDe(ctx, d.Chave)
		if err != nil {
			return err
		}
		mapas[d.Chave] = m
		l := LinhaConferencia{Recurso: d.Chave, Titulo: d.Titulo, Tipo: "contagem", Erros: len(c.erros[d.Chave]), Divergencias: []DivergenciaConf{}}
		var fonte []regFonte
		total := 0
		if d.semTx {
			c.naoConferidoContagem(d, 0, len(m), "As fotos são conferidas no relatório da execução.")
			continue
		}
		lido := false // a origem foi lida inteira (uma vez só)
		if !c.leve && (ehIgnoravel(d.Chave) || d.Chave == "clientes") {
			var parcial bool
			var err error
			if fonte, parcial, err = lerFonte(ctx, c.cli, d, c.x); err != nil {
				return err
			}
			if parcial {
				c.naoConferidoContagem(d, len(fonte), len(m), "O usuário dos tokens não tem acesso a este recurso (ou a alguma loja) no GestãoClick: não foi possível conferir.")
				continue
			}
			total, lido = len(fonte), true
		} else {
			var parcial bool
			var err error
			if total, parcial, err = totalOrigem(ctx, c.cli, d, c.x); err != nil {
				return err
			}
			if parcial {
				c.naoConferidoContagem(d, total, len(m), "O usuário dos tokens não tem acesso a este recurso (ou a alguma loja) no GestãoClick: não foi possível conferir.")
				continue
			}
			if c.leve && ehIgnoravel(d.Chave) {
				c.naoConferidoContagem(d, total, len(m), "Só a conferência completa («Conferir agora») separa o que é ignorado intencionalmente (saldo zero, conta quitada, grupo sem nome).")
				continue
			}
		}
		var dest destino
		nDest := 0
		verificavel := false
		switch d.Chave {
		case "clientes", "fornecedores", "transportadoras", "funcionarios", "produtos", "servicos", "categorias", "contas_receber", "contas_pagar":
			verificavel = true
			var err error
			if dest, err = s.destinoDe(ctx, d.Chave, idsDoMapa(m)); err != nil {
				if semPermissao(err) {
					c.naoConferidoContagem(d, total, 0, "Sem permissão para ver este cadastro: não foi possível conferir.")
					continue
				}
				return err
			}
			if dest.contas != nil {
				c.contas[d.Chave] = dest.contas
			}
			for _, nid := range m {
				if dest.existe[nid] {
					nDest++
				}
			}
		default:
			// estoque (conferido pelas linhas de valor) e histórico (tabela da própria migração): vale o mapa
			nDest = len(m)
			if d.Grupo == "historico" {
				if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
					return tx.QueryRow(ctx, `SELECT count(*) FROM migracao_gc_ids m JOIN migracao_gc_historico h ON h.id = m.nitrous_id WHERE m.recurso = $1`, d.Chave).Scan(&nDest)
				}); err != nil {
					return err
				}
			}
		}
		// no completo, total diferente do mapa pede a lista: lê a origem (só se ainda não leu)
		if !c.leve && !lido && total != nDest {
			var parcial bool
			var err error
			if fonte, parcial, err = lerFonte(ctx, c.cli, d, c.x); err != nil {
				return err
			}
			if parcial {
				c.naoConferidoContagem(d, total, nDest, "O usuário dos tokens não tem acesso a alguma loja no GestãoClick: não foi possível conferir.")
				continue
			}
			total, lido = len(fonte), true
		}
		ignorados := 0
		if lido {
			fontes[d.Chave] = fonte
			for _, r := range fonte {
				if !r.migravel {
					ignorados++
					continue
				}
				nid, mapeado := m[r.ext]
				if mapeado && (!verificavel || dest.existe[nid]) {
					continue
				}
				l.Divergencias = append(l.Divergencias, c.divergencia(d.Chave, r.ext, r.ref, mapeado))
			}
		} else if verificavel {
			// leve: sem a origem, vale o que o mapa e os erros da execução já dizem
			feitos := map[string]bool{}
			for ext, nid := range m {
				if !dest.existe[nid] {
					feitos[ext] = true
					l.Divergencias = append(l.Divergencias, c.divergencia(d.Chave, ext, "", true))
				}
			}
			for ext := range c.erros[d.Chave] {
				if !feitos[ext] {
					l.Divergencias = append(l.Divergencias, c.divergencia(d.Chave, ext, "", false))
				}
			}
			sort.Slice(l.Divergencias, func(i, j int) bool { return l.Divergencias[i].ExternoID < l.Divergencias[j].ExternoID })
		}
		l.Ignorados = ignorados
		l.Origem, l.Destino = fmt.Sprint(total), fmt.Sprint(nDest)
		dif := total - ignorados - nDest
		l.Diferenca = fmt.Sprint(dif)
		l.Estado = "ok"
		if dif != 0 {
			l.Estado = "diferenca"
			if dif < 0 {
				l.Observacao = "Há mais registros no Nitrous do que na origem (excluídos do GestãoClick após a migração, ou criados diretamente no Nitrous)."
			} else if c.leve && !lido {
				l.Observacao = "Conferência leve: «Conferir agora» lista os registros não migrados."
			}
		}
		if d.Chave == "estoque" {
			l.Observacao = strings.TrimSpace(l.Observacao + " O saldo e o custo de cada loja estão nas conferências de valor abaixo.")
		}
		l.Divergencias = cortar(l.Divergencias)
		c.add(l)
		if d.Chave == "clientes" && !c.leve {
			var ativosOrigem, ativosDestino int
			for _, r := range fonte {
				if r.ativo && r.migravel {
					ativosOrigem++
				}
			}
			for _, nid := range m {
				if dest.existe[nid] && dest.ativo[nid] {
					ativosDestino++
				}
			}
			c.linhaValor("clientes_ativos", "Clientes ativos", decimal.NewFromInt(int64(ativosOrigem)), decimal.NewFromInt(int64(ativosDestino)), "", nil)
		}
	}
	if c.leve {
		return nil
	}
	// valores de contas em aberto (total e por loja) e de estoque (por loja), depois das contagens
	for _, d := range defs {
		if d.Chave == "estoque" {
			if err := s.conferirEstoque(ctx, c, fontes["estoque"], mapas["produtos"]); err != nil {
				return err
			}
		}
		if d.Chave == "contas_receber" || d.Chave == "contas_pagar" {
			c.valoresContas(d.Chave, fontes[d.Chave], mapas[d.Chave])
		}
	}
	return nil
}

// divergencia monta a linha de um registro que não fechou, com o motivo já sem dado pessoal.
func (c *contexto) divergencia(recurso, ext, ref string, mapeado bool) DivergenciaConf {
	dv := DivergenciaConf{ExternoID: ext, Ref: ref}
	switch msg := c.erros[recurso][ext]; {
	case msg != "":
		dv.Motivo = "Erro na migração: " + limparMotivo(msg)
	case mapeado:
		dv.Motivo = "O registro do Nitrous não existe mais (excluído após a migração)."
		dv.Obsoleto = true
	default:
		dv.Motivo = "Não foi migrado e não houve erro: execute a migração novamente."
	}
	return dv
}
