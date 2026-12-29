package migracao

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/itens"
	gc "nitrous/api/internal/migracao/gestaoclick"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/num"
)

// Produtos pela API (gestaoclick-63). GET /produtos sem loja_id traz só a loja padrão dos tokens, então o catálogo é lido loja a
// loja. O mesmo id nas duas lojas é um item só: a primeira loja (na ordem do id) cria o cadastro e dá o preço base; as outras só
// acrescentam os preços das tabelas delas, a disponibilidade e as variações que faltam («complemento»). A unidade não vem em
// /produtos: sai da posição de estoque.

// unidadesDoEstoque lê a posição de estoque de cada loja ligada e devolve a unidade de cada produto (a primeira que aparecer).
func unidadesDoEstoque(ctx context.Context, cli *gc.Cliente, o OpcoesGC, mapa map[string]uuid.UUID) (map[string]string, error) {
	out := map[string]string{}
	d, _ := defDe("estoque")
	for _, u := range d.unidades(o, mapa, time.Now()) {
		if _, err := lerPaginas(ctx, cli, d, u, func(pg gc.Pagina) error {
			for _, raw := range pg.Itens {
				var e gc.EstoqueItem
				if gc.Decodificar(raw, &e) == nil && e.ProdutoID != "" && e.Unidade != "" && out[e.ProdutoID.S()] == "" {
					out[e.ProdutoID.S()] = e.Unidade.S()
				}
			}
			return nil
		}); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// contarDistintos lê o recurso inteiro e conta os ids diferentes: o produto que está nas duas lojas conta uma vez.
func contarDistintos(ctx context.Context, cli *gc.Cliente, d defRecurso, o OpcoesGC, mapa map[string]uuid.UUID) (total int, parcial bool, err error) {
	vistos := map[string]bool{}
	for _, u := range d.unidades(o, mapa, time.Now()) {
		sem, err := lerPaginas(ctx, cli, d, u, func(pg gc.Pagina) error {
			for _, raw := range pg.Itens {
				if ext := d.externo(raw, u); ext != "" {
					vistos[ext] = true
				}
			}
			return nil
		})
		if err != nil {
			return 0, parcial, err
		}
		parcial = parcial || sem
	}
	return len(vistos), parcial, nil
}

// tabelaDe devolve a nossa tabela de preço da tabela do GestãoClick (uma por loja lá), criando-a na primeira vez (nova).
func (r *rodada) tabelaDe(ctx context.Context, tx pgx.Tx, tipoID, nome string, loja uuid.UUID) (uuid.UUID, bool, error) {
	if id, ok := r.tabelas[tipoID]; ok {
		return id, false, nil
	}
	id, achou, err := r.idDe(ctx, tx, recursoTabelas, tipoID)
	if err != nil {
		return uuid.Nil, false, err
	}
	if achou {
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM tabelas_preco WHERE id = $1)`, id).Scan(&achou); err != nil {
			return uuid.Nil, false, err
		}
	}
	if !achou {
		if id, err = r.s.it.TabelaMigracaoTx(ctx, tx, nome, loja); err != nil {
			return uuid.Nil, false, err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO migracao_gc_ids (tenant_id, recurso, externo_id, nitrous_id, execucao_id) VALUES (app_tenant(), $1, $2, $3, $4)
			ON CONFLICT (tenant_id, recurso, externo_id) DO UPDATE SET nitrous_id = EXCLUDED.nitrous_id, updated_at = now()`,
			recursoTabelas, tipoID, id, num.UUIDOuNil(r.execID)); err != nil {
			return uuid.Nil, false, err
		}
	}
	r.tabelas[tipoID] = id
	return id, !achou, nil
}

// lojaBase é a loja do GestãoClick que dá o preço da tabela padrão: a primeira (na ordem do id) entre as ligadas agora e as já
// lidas em execuções anteriores.
func (r *rodada) lojaBase(ctx context.Context, tx pgx.Tx) (string, error) {
	if r.baseGC == "" {
		var antes string
		if err := tx.QueryRow(ctx, `SELECT coalesce(min(split_part(externo_id, '@', 2) COLLATE "C"), '') FROM migracao_gc_ids WHERE recurso = $1`,
			recursoPorLoja("produtos")).Scan(&antes); err != nil {
			return "", err
		}
		for gcID := range r.mapa {
			if antes == "" || gcID < antes {
				antes = gcID
			}
		}
		r.baseGC = antes
	}
	return r.baseGC, nil
}

// precosDe liga cada preço do produto à tabela dele na loja. Na loja que não dá o preço base, a tabela que repete o preço de venda
// do produto lá é o preço daquela loja: fica «por regras», e é o que ela vende sem ninguém escolher tabela.
func (r *rodada) precosDe(ctx context.Context, tx pgx.Tx, u unidadeGC, valores []gc.ValorProduto, venda string) ([]itens.PrecoInput, []string, error) {
	if u.loja == uuid.Nil {
		return nil, nil, nil // sem loja no mapa não há como ligar a tabela a uma loja
	}
	base, err := r.lojaBase(ctx, tx)
	if err != nil {
		return nil, nil, err
	}
	out, avisos := []itens.PrecoInput{}, []string{}
	procurar := u.lojaGC != base && r.mapa[base] != u.loja && venda != ""
	for _, v := range valores {
		nome := strings.TrimSpace(v.NomeTipo.S())
		if v.TipoID == "" || nome == "" || v.ValorVenda.S() == "" {
			continue
		}
		n := numeroDe("O preço da tabela "+nome, v.ValorVenda, &avisos)
		if n == "" {
			continue
		}
		id, nova, err := r.tabelaDe(ctx, tx, v.TipoID.S(), nome, u.loja)
		if err != nil {
			return nil, nil, err
		}
		if nova {
			r.novasTabelas[id] = true
		}
		if procurar && decimal.RequireFromString(n).Equal(decimal.RequireFromString(venda)) {
			procurar = false // só a primeira tabela que repete o preço
			// só na execução que criou a tabela: depois, o que mudarem nela no Nitrous vale
			if r.novasTabelas[id] {
				var feita bool
				if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM tabela_preco_regras WHERE tabela_id = $1)`, id).Scan(&feita); err != nil {
					return nil, nil, err
				}
				if !feita {
					ok, err := r.s.it.TabelaPropriaDaLojaTx(ctx, tx, id, u.loja)
					if err != nil {
						return nil, nil, err
					}
					if !ok {
						delete(r.novasTabelas, id) // um aviso só
						avisos = append(avisos, "A tabela "+nome+" é usada pelas duas lojas: o preço próprio desta loja não foi importado; confira os preços.")
					}
				}
			}
		}
		out = append(out, itens.PrecoInput{TabelaID: id, Valor: &n})
	}
	return out, avisos, nil
}

// ocupado diz se outro produto (que não seja alvo nem variação dele) já usa o código ou o código de barras.
func ocupado(ctx context.Context, tx pgx.Tx, coluna, valor string, alvo uuid.UUID) (bool, error) {
	col := "codigo"
	if coluna == "codigo_barras" {
		col = "codigo_barras"
	}
	var ok bool
	// x:ok sql: col é um dos dois literais acima
	err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM itens WHERE `+col+` = $1 AND deleted_at IS NULL AND id <> $2 AND pai_id IS DISTINCT FROM $2)`, valor, alvo).Scan(&ok)
	return ok, err
}

// chavesDoProduto ajusta o código e o código de barras antes de gravar: o GestãoClick deixa repetir os dois (o Nitrous não), e
// dois cadastros diferentes de lá nunca podem virar um só aqui. O repetido sai, com aviso no relatório.
func (r *rodada) chavesDoProduto(ctx context.Context, tx pgx.Tx, externo string, in *itens.ItemInput) (alvo uuid.UUID, avisos []string, err error) {
	if strings.EqualFold(in.CodigoBarras, "SEM GTIN") {
		in.CodigoBarras = ""
	}
	reserva := "GC-" + externo // chave estável: reexecutar acha o mesmo item
	if r.jaMapeado {
		alvo = r.mapeadoID
		var codigo string
		if err := tx.QueryRow(ctx, `SELECT codigo FROM itens WHERE id = $1 AND deleted_at IS NULL`, alvo).Scan(&codigo); err == nil {
			in.Codigo = codigo // o cadastro que já existe mantém o código dele
		} else if err != pgx.ErrNoRows {
			return alvo, nil, err
		}
	} else {
		id, achou, err := itens.ItemPorChave(ctx, tx, itens.Produto, in.Codigo, in.CodigoBarras)
		if err != nil {
			return alvo, nil, err
		}
		if achou {
			var deOutro bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM migracao_gc_ids WHERE recurso = 'produtos' AND nitrous_id = $1 AND externo_id <> $2)`, id, externo).Scan(&deOutro); err != nil {
				return alvo, nil, err
			}
			if !deOutro {
				alvo = id // já estava no Nitrous (planilha ou cadastro): atualiza
			}
		}
	}
	if in.Codigo != "" {
		if usado, err := ocupado(ctx, tx, "codigo", in.Codigo, alvo); err != nil {
			return alvo, nil, err
		} else if usado {
			avisos = append(avisos, fmt.Sprintf("Código \"%s\" repetido no GestãoClick: foi importado como %s.", in.Codigo, reserva))
			in.Codigo = reserva
		}
	}
	if in.CodigoBarras != "" {
		if usado, err := ocupado(ctx, tx, "codigo_barras", in.CodigoBarras, alvo); err != nil {
			return alvo, nil, err
		} else if usado {
			avisos = append(avisos, fmt.Sprintf("Código de barras \"%s\" repetido no GestãoClick: este produto foi importado sem ele.", in.CodigoBarras))
			in.CodigoBarras = ""
		}
	}
	if in.Codigo == "" && in.CodigoBarras == "" {
		in.Codigo = reserva
	}
	return alvo, avisos, nil
}

// chavesDasVariacoes faz o mesmo nas variações: código repetido vira o sequencial do produto e o código de barras repetido sai.
func chavesDasVariacoes(ctx context.Context, tx pgx.Tx, alvo uuid.UUID, in itens.ItemInput, vars []itens.Variacao) (avisos []string, err error) {
	codigos, barras := map[string]bool{in.Codigo: true}, map[string]bool{in.CodigoBarras: true}
	for i := range vars {
		v := &vars[i]
		if v.Codigo != "" {
			usado, err := ocupado(ctx, tx, "codigo", v.Codigo, alvo)
			if err != nil {
				return nil, err
			}
			if usado || codigos[v.Codigo] {
				v.Codigo = ""
			}
			codigos[v.Codigo] = true
		}
		if v.CodigoBarras != "" {
			usado, err := ocupado(ctx, tx, "codigo_barras", v.CodigoBarras, alvo)
			if err != nil {
				return nil, err
			}
			if usado || barras[v.CodigoBarras] {
				avisos = append(avisos, fmt.Sprintf("Código de barras \"%s\" da variação %s repetido no GestãoClick: a variação foi importada sem ele.", v.CodigoBarras, v.Variacao))
				v.CodigoBarras = ""
			}
			barras[v.CodigoBarras] = true
		}
	}
	return avisos, nil
}

func procProduto(ctx context.Context, tx pgx.Tx, r *rodada, u unidadeGC, raw json.RawMessage) (resultadoGC, error) {
	var p gc.Produto
	if err := gc.Decodificar(raw, &p); err != nil {
		return resultadoGC{}, inesperado()
	}
	ref := p.Nome.S()
	if r.jaMapeado {
		if fica, err := r.preservar(ctx, tx, r.mapeadoID); err != nil || fica {
			return resultadoGC{acao: "ignorar", ref: ref, avisos: []string{msgEditado}}, err
		}
	}
	// nada derruba o produto: o que não serve num campo fica em branco ou vai para a descrição, com aviso
	var avisos []string
	numero := func(rotulo string, t gc.Txt) string { return numeroDe(rotulo, t, &avisos) }
	pb, pl := p.Fiscal.PesoBruto, p.Fiscal.PesoLiquido
	if pb == "" {
		pb = p.Peso
	}
	in := itens.ItemInput{Nome: p.Nome.S(), Codigo: strings.TrimSpace(p.CodigoInterno.S()), CodigoBarras: strings.TrimSpace(p.CodigoBarra.S()),
		Custo: numero("O custo", p.ValorCusto), Descricao: p.Descricao.S(), NCM: br.Digits(p.Fiscal.NCM.S()), CEST: br.Digits(p.Fiscal.CEST.S()),
		PesoBruto: numero("O peso bruto", pb), PesoLiquido: numero("O peso líquido", pl), Largura: numero("A largura", p.Largura), Altura: numero("A altura", p.Altura),
		Comprimento: numero("O comprimento", p.Comprimento)}
	for _, campo := range []*string{&in.PesoBruto, &in.PesoLiquido, &in.Largura, &in.Altura, &in.Comprimento} {
		if *campo != "" && decimal.RequireFromString(*campo).IsZero() {
			*campo = ""
		}
	}
	if o := strings.TrimSpace(p.Fiscal.Origem.S()); o != "" {
		if n, ok := itens.OrigemDaPlanilha(o); !ok {
			avisos = append(avisos, "Origem da mercadoria ilegível: ficou em branco; confira antes de emitir nota.")
		} else {
			in.Origem = &n
		}
	}
	if p.Ativo != "" {
		a := p.Ativo.Bool()
		in.Ativo = &a
	}
	if p.MovimentaEstoque != "" {
		m := p.MovimentaEstoque.Bool()
		in.MovimentaEstoque = &m
	}
	venda := numero("O preço de venda", p.ValorVenda)
	if p.PossuiVariacao.Bool() {
		for _, vr := range p.Variacoes {
			x := vr.Variacao
			if x.Nome == "" {
				continue
			}
			va := itens.Variacao{Variacao: x.Nome.S(), Codigo: x.Codigo.S(), CodigoBarras: x.CodigoBarra.S()}
			if len(x.Valores) > 0 {
				if s, ok := numAPI(x.Valores[0].ValorVenda); ok && s != "" && s != venda && !strings.HasPrefix(s, "-") {
					va.Valor = &s
				}
			}
			in.Variacoes = append(in.Variacoes, va)
		}
	}
	avisos = append(avisos, itens.AjustarParaMigracao(&in, p.ID.S())...)
	variacoes := in.Variacoes
	in.Variacoes = nil
	precos, a, err := r.precosDe(ctx, tx, u, p.Valores, venda)
	if err != nil {
		return resultadoGC{ref: ref}, err
	}
	avisos = append(avisos, a...)
	var lojas []uuid.UUID
	if u.loja != uuid.Nil {
		lojas = []uuid.UUID{u.loja}
	}
	grade := false
	if r.jaMapeado {
		if err := tx.QueryRow(ctx, `SELECT possui_variacoes FROM itens WHERE id = $1`, r.mapeadoID).Scan(&grade); err != nil && err != pgx.ErrNoRows {
			return resultadoGC{ref: ref}, err
		}
	}
	// outra loja do mesmo produto, ou a grade já migrada: só preços, disponibilidade e variações que faltam
	if r.complemento || grade {
		if !grade && len(variacoes) > 0 {
			avisos = append(avisos, "Este produto tem variações nesta loja, mas foi importado sem grade pela outra: as variações não foram criadas.")
		}
		a, err := chavesDasVariacoes(ctx, tx, r.mapeadoID, itens.ItemInput{}, variacoes)
		if err != nil {
			return resultadoGC{ref: ref}, err
		}
		c := itens.Complemento{Precos: precos, Lojas: lojas, Variacoes: variacoes}
		if !r.complemento {
			c.ValorVenda = venda
		}
		mudou, err := r.s.it.ComplementarTx(ctx, tx, r.mapeadoID, c, r.cache)
		if err != nil {
			return resultadoGC{ref: ref}, err
		}
		acao := "ignorar"
		if mudou {
			acao = "atualizar"
		}
		return resultadoGC{acao: acao, id: r.mapeadoID, ref: ref, avisos: append(avisos, a...)}, nil
	}
	alvo, a, err := r.chavesDoProduto(ctx, tx, p.ID.S(), &in)
	if err != nil {
		return resultadoGC{ref: ref}, err
	}
	avisos = append(avisos, a...)
	if len(variacoes) > 0 {
		a, err := chavesDasVariacoes(ctx, tx, alvo, in, variacoes)
		if err != nil {
			return resultadoGC{ref: ref}, err
		}
		avisos = append(avisos, a...)
		in.PossuiVariacoes, in.Variacoes = true, variacoes
	}
	unidade := p.SiglaUnidade.S()
	if unidade == "" {
		unidade = p.Unidade.S()
	}
	if unidade == "" {
		unidade = r.unidadeDe[p.ID.S()]
	}
	criado, id, err := r.s.it.UpsertTx(ctx, tx, itens.Produto, itens.LinhaMigracao{In: in, Grupo: p.NomeGrupo.S(), Unidade: unidade, ValorVenda: venda, Lojas: lojas, Precos: precos}, r.cache)
	if err != nil {
		return resultadoGC{ref: ref}, err
	}
	return resultadoGC{acao: acaoDe(criado), id: id, ref: ref, avisos: avisos}, nil
}
