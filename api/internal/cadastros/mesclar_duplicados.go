package cadastros

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"
	"unicode"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/perms"
)

// CAD-01: detecção de cadastros duplicados. Reaproveita a normalização da busca (br.Doc, br.Digits, br.Normalize) e a
// distância de edição (br.Semelhanca); nada de comparar texto cru.

// Motivos de um grupo de duplicados.
const (
	MotivoDocumento = "documento"
	MotivoTelefone  = "telefone"
	MotivoNome      = "nome"
)

// GrupoDuplicado é um conjunto de cadastros que parecem a mesma pessoa e o motivo (o valor em comum).
type GrupoDuplicado struct {
	Motivo  string         `json:"motivo" enum:"documento,telefone,nome" doc:"Por que parecem o mesmo cadastro: mesmo CPF/CNPJ, mesmo telefone ou nome parecido"`
	Chave   string         `json:"chave" doc:"O valor em comum (documento formatado, telefone só com dígitos ou o nome normalizado)"`
	Pessoas []PessoaResumo `json:"pessoas"`
}

// ListaDuplicados é a resposta de Duplicados.
type ListaDuplicados struct {
	Grupos   []GrupoDuplicado `json:"grupos"`
	Truncado bool             `json:"truncado,omitempty" required:"false" doc:"A comparação de nomes parecidos parou no limite de comparações: pode haver mais duplicados do que a lista mostra"`
}

type candidato struct {
	id    uuid.UUID
	tipo  string
	doc   string
	fones []string
	nomes []string // nome fantasia e razão social, normalizados
}

const (
	maxGruposDuplicados   = 500
	maxPessoasPorTelefone = 6 // telefone em 7+ cadastros é número de central/loja, não duplicado
	maxComparacoesNome    = 3_000_000
	minLetrasNome         = 8    // nomes curtos demais batem por acaso
	semelhancaNomeMinima  = 0.90 // 90% de letras iguais na distância de edição
)

var palavrasNome = map[string]bool{"de": true, "da": true, "do": true, "das": true, "dos": true, "e": true}

// chaveNome normaliza o nome para comparar: sem acento, sem pontuação, sem "de/da/do" e com as palavras em ordem alfabética
// («Silva, Maria da» e «Maria da Silva» têm a mesma chave).
func chaveNome(s string) string {
	ps := strings.FieldsFunc(br.Normalize(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	out := ps[:0]
	for _, p := range ps {
		if !palavrasNome[p] {
			out = append(out, p)
		}
	}
	sort.Strings(out)
	return strings.Join(out, " ")
}

// chaveTelefone devolve os dígitos para comparar (sem «55» do país); vazio quando não dá para confiar no número.
func chaveTelefone(s string) string {
	d := br.Digits(s)
	if len(d) > 11 && strings.HasPrefix(d, "55") {
		d = d[2:]
	}
	d = strings.TrimLeft(d, "0")
	if len(d) < 8 || strings.Count(d, d[:1]) == len(d) {
		return ""
	}
	if len(d) > 10 {
		d = d[len(d)-10:]
	}
	return d
}

// Duplicados lista os grupos de cadastros ativos do papel que parecem repetidos: mesmo CPF/CNPJ, mesmo telefone ou nome parecido.
// Cadastros já absorvidos por uma mesclagem não entram.
func (s *Service) Duplicados(ctx context.Context, papel Papel, limite int) (ListaDuplicados, error) {
	if err := perms.Require(ctx, papel.perm("ver")); err != nil {
		return ListaDuplicados{}, err
	}
	if limite <= 0 || limite > maxGruposDuplicados {
		limite = 100
	}
	var cands []candidato
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		c := db.NovasCondicoes("p.papel = $1", "p.deleted_at IS NULL", "p.ativo", "NOT EXISTS (SELECT 1 FROM cadastro_mesclagens m WHERE m.origem_id = p.id)").ComArgs(string(papel))
		if papel == Cliente { // PERM-05: só os cadastros da carteira da pessoa entram na busca de repetidos
			pred, err := acesso.Escopo(ctx, tx, acesso.DomClientes, acesso.OpVer)
			if err != nil {
				return err
			}
			pred.Aplicar(c, "p")
		}
		rows, err := tx.Query(ctx, `SELECT p.id, p.tipo_pessoa, p.nome, coalesce(p.razao_social,''), coalesce(p.documento,''), coalesce(p.telefone,''), coalesce(p.celular,'')
			FROM pessoas p `+c.Clausula(), c.Args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var c candidato
			var nome, razao, doc, tel, cel string
			if err := rows.Scan(&c.id, &c.tipo, &nome, &razao, &doc, &tel, &cel); err != nil {
				return err
			}
			c.doc = br.Doc(doc)
			for _, f := range []string{tel, cel} {
				if k := chaveTelefone(f); k != "" && (len(c.fones) == 0 || c.fones[0] != k) {
					c.fones = append(c.fones, k)
				}
			}
			for _, n := range []string{nome, razao} {
				if k := chaveNome(n); len([]rune(k)) >= minLetrasNome && !slices.Contains(c.nomes, k) {
					c.nomes = append(c.nomes, k)
				}
			}
			cands = append(cands, c)
		}
		return rows.Err()
	})
	if err != nil {
		return ListaDuplicados{}, err
	}
	grupos, truncado := agruparDuplicados(cands)
	if len(grupos) > limite {
		grupos = grupos[:limite]
	}
	out := ListaDuplicados{Grupos: []GrupoDuplicado{}, Truncado: truncado}
	if len(grupos) == 0 {
		return out, nil
	}
	todos := map[uuid.UUID]bool{}
	var ids []uuid.UUID
	for _, g := range grupos {
		for _, id := range g.ids {
			if !todos[id] {
				todos[id] = true
				ids = append(ids, id)
			}
		}
	}
	resumos, _, err := s.Listar(ctx, papel, Filtro{IDs: ids, PerPage: len(ids), Page: 1})
	if err != nil {
		return out, err
	}
	porID := map[uuid.UUID]PessoaResumo{}
	for _, r := range resumos {
		porID[r.ID] = r
	}
	for _, g := range grupos {
		item := GrupoDuplicado{Motivo: g.motivo, Chave: g.chave, Pessoas: []PessoaResumo{}}
		if g.motivo == MotivoDocumento {
			item.Chave = acesso.Texto(ctx, acesso.ClassePessoal, "documento", br.FormatDoc(g.chave))
		}
		if g.motivo == MotivoTelefone {
			item.Chave = acesso.Texto(ctx, acesso.ClasseContato, "telefone", g.chave)
		}
		for _, id := range g.ids {
			if r, ok := porID[id]; ok {
				item.Pessoas = append(item.Pessoas, r)
			}
		}
		sort.SliceStable(item.Pessoas, func(i, j int) bool { return item.Pessoas[i].Codigo < item.Pessoas[j].Codigo })
		if len(item.Pessoas) >= 2 {
			out.Grupos = append(out.Grupos, item)
		}
	}
	return out, nil
}

type grupoBruto struct {
	motivo string
	chave  string
	ids    []uuid.UUID
}

// agruparDuplicados é pura (sem banco): documento igual, telefone igual e nome igual ou parecido. Um grupo que já está contido
// num de motivo mais forte não aparece de novo.
func agruparDuplicados(cands []candidato) ([]grupoBruto, bool) {
	var out []grupoBruto
	vistos := map[string]bool{} // conjuntos de ids já listados

	adicionar := func(motivo, chave string, ids []uuid.UUID) {
		if len(ids) < 2 {
			return
		}
		sort.Slice(ids, func(i, j int) bool { return ids[i].String() < ids[j].String() })
		var b strings.Builder
		for _, id := range ids {
			b.WriteString(id.String())
		}
		if vistos[b.String()] {
			return
		}
		vistos[b.String()] = true
		out = append(out, grupoBruto{motivo, chave, ids})
	}

	porDoc := map[string][]uuid.UUID{}
	for _, c := range cands {
		if len(c.doc) >= 5 {
			porDoc[c.doc] = append(porDoc[c.doc], c.id)
		}
	}
	for _, k := range chavesOrdenadas(porDoc) {
		adicionar(MotivoDocumento, k, porDoc[k])
	}

	porFone := map[string][]uuid.UUID{}
	for _, c := range cands {
		for _, f := range c.fones {
			porFone[f] = append(porFone[f], c.id)
		}
	}
	for _, k := range chavesOrdenadas(porFone) {
		if ids := porFone[k]; len(ids) <= maxPessoasPorTelefone {
			adicionar(MotivoTelefone, k, ids)
		}
	}

	porNome := map[string][]uuid.UUID{}
	for _, c := range cands {
		for _, n := range c.nomes {
			porNome[n] = append(porNome[n], c.id)
		}
	}
	for _, k := range chavesOrdenadas(porNome) {
		adicionar(MotivoNome, k, dedupIDs(porNome[k]))
	}
	pares, truncado := paresNomeParecido(cands)
	for _, par := range pares {
		adicionar(MotivoNome, par.chave, par.ids)
	}

	// grupos de telefone ou nome contidos em outro de motivo mais forte não acrescentam nada
	return semContidos(out), truncado
}

func dedupIDs(ids []uuid.UUID) []uuid.UUID {
	seen := map[uuid.UUID]bool{}
	out := ids[:0:0]
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

func chavesOrdenadas(m map[string][]uuid.UUID) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}

func semContidos(gs []grupoBruto) []grupoBruto {
	rank := map[string]int{MotivoDocumento: 0, MotivoTelefone: 1, MotivoNome: 2}
	sort.SliceStable(gs, func(i, j int) bool {
		if rank[gs[i].motivo] != rank[gs[j].motivo] {
			return rank[gs[i].motivo] < rank[gs[j].motivo]
		}
		return len(gs[i].ids) > len(gs[j].ids)
	})
	var out []grupoBruto
	for _, g := range gs {
		contido := false
		for _, o := range out {
			if rank[o.motivo] < rank[g.motivo] && subconjunto(g.ids, o.ids) {
				contido = true
				break
			}
		}
		if !contido {
			out = append(out, g)
		}
	}
	return out
}

func subconjunto(a, b []uuid.UUID) bool {
	set := map[uuid.UUID]bool{}
	for _, id := range b {
		set[id] = true
	}
	for _, id := range a {
		if !set[id] {
			return false
		}
	}
	return true
}

// paresNomeParecido acha nomes quase iguais (erro de digitação, letra trocada). Para não comparar todos com todos, só compara nomes
// que começam com a mesma palavra (a primeira da chave) e têm tamanho parecido (mesma faixa de 3 letras ou a vizinha), do mesmo tipo de
// pessoa. Erro de digitação na primeira palavra não é achado. Devolve também se o limite de comparações foi atingido.
func paresNomeParecido(cands []candidato) (pares []grupoBruto, truncado bool) {
	type item struct {
		id   uuid.UUID
		tipo string
		nome []rune
		txt  string
	}
	var itens []item
	for _, c := range cands {
		for _, n := range c.nomes {
			itens = append(itens, item{c.id, c.tipo, []rune(n), n})
		}
	}
	faixa := func(it item) int { return len(it.nome) / 3 }
	primeira := func(it item) string {
		if i := strings.IndexByte(it.txt, ' '); i > 0 {
			return it.txt[:i]
		}
		return it.txt
	}
	blocos := map[string][]int{}
	for i, it := range itens {
		k := fmt.Sprintf("%s|%d", primeira(it), faixa(it))
		blocos[k] = append(blocos[k], i)
	}
	chaves := make([]string, 0, len(blocos))
	for k := range blocos {
		chaves = append(chaves, k)
	}
	sort.Strings(chaves)
	comparacoes := 0
	comparar := func(i, j int) bool { // false: parar (limite)
		if itens[i].id == itens[j].id || itens[i].tipo != itens[j].tipo || itens[i].txt == itens[j].txt {
			return true
		}
		if d := len(itens[i].nome) - len(itens[j].nome); d > 2 || d < -2 {
			return true
		}
		if comparacoes++; comparacoes > maxComparacoesNome {
			return false
		}
		if br.Semelhanca(itens[i].txt, itens[j].txt) >= semelhancaNomeMinima {
			pares = append(pares, grupoBruto{MotivoNome, itens[i].txt, []uuid.UUID{itens[i].id, itens[j].id}})
		}
		return true
	}
	for _, k := range chaves {
		b := blocos[k]
		for x := 0; x < len(b); x++ {
			for y := x + 1; y < len(b); y++ {
				if !comparar(b[x], b[y]) {
					return pares, true
				}
			}
		}
		// faixa vizinha (o mesmo nome com 1 letra a mais pode cair na faixa seguinte)
		p := strings.LastIndexByte(k, '|')
		var f int
		fmt.Sscanf(k[p+1:], "%d", &f)
		for _, j := range blocos[fmt.Sprintf("%s|%d", k[:p], f+1)] {
			for _, i := range b {
				if !comparar(i, j) {
					return pares, true
				}
			}
		}
	}
	return pares, false
}
