package segredo

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrSemBanco é o que a contagem devolve quando não há como ler o banco com acesso entre empresas.
var ErrSemBanco = errors.New("sem acesso ao banco para contar os segredos")

// SituacaoCofre diz em que chave estão os segredos gravados.
type SituacaoCofre struct {
	ChaveAtual int            `json:"chave_atual" doc:"Id da chave que cifra hoje"`
	Total      int            `json:"total" doc:"Segredos cifrados gravados"`
	NaAtual    int            `json:"na_chave_atual"`
	EmAnterior int            `json:"em_chave_anterior" doc:"Segredos ainda em chave anterior: a chave antiga só pode ser removida do ambiente quando for 0"`
	PorChave   map[string]int `json:"por_chave" doc:"Quantos segredos há em cada id de chave"`
	Ausentes   []int          `json:"chaves_ausentes" doc:"Ids em uso que não estão no ambiente (informe em NITROUS_FISCAL_KEYS_ANTERIORES)"`
}

func colunaSegredo(e Entrada) string { return `"` + e.Coluna + `"` }

// Contar lê, em todas as empresas, em que chave está cada segredo registrado. Precisa de um pool que enxergue todas as empresas
// (o administrativo): o papel da aplicação, com RLS, não enxerga nenhuma linha sem empresa.
func Contar(ctx context.Context, pool *pgxpool.Pool, c *Cofre) (SituacaoCofre, error) {
	if c == nil {
		return SituacaoCofre{}, ErrNaoConfigurado
	}
	out := SituacaoCofre{ChaveAtual: int(c.IDAtual()), PorChave: map[string]int{}, Ausentes: []int{}}
	for _, e := range Registro() {
		// x:ok sql: colunaSegredo(e) e e.Tabela vêm do registro fechado de segredos do pacote; prefixo em $1
		rows, err := pool.Query(ctx, fmt.Sprintf(`SELECT get_byte(%[1]s, $1), count(*) FROM %[2]s WHERE %[1]s IS NOT NULL AND octet_length(%[1]s) > $1 GROUP BY 1`,
			colunaSegredo(e), e.Tabela), e.Prefixo)
		if err != nil {
			return SituacaoCofre{}, fmt.Errorf("contar %s: %w", e.Nome(), err)
		}
		for rows.Next() {
			var id, n int
			if err := rows.Scan(&id, &n); err != nil {
				rows.Close()
				return SituacaoCofre{}, err
			}
			out.PorChave[fmt.Sprint(id)] += n
			out.Total += n
			if id == int(c.IDAtual()) {
				out.NaAtual += n
			} else {
				out.EmAnterior += n
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return SituacaoCofre{}, err
		}
	}
	conhecidas := map[int]bool{}
	for _, id := range c.IDs() {
		conhecidas[int(id)] = true
	}
	for k := range out.PorChave {
		var id int
		fmt.Sscan(k, &id)
		if !conhecidas[id] {
			out.Ausentes = append(out.Ausentes, id)
		}
	}
	sort.Ints(out.Ausentes)
	return out, nil
}

// ResultadoEntrada é o relatório de uma coluna.
type ResultadoEntrada struct {
	Entrada   string   `json:"entrada"`
	Pendentes int      `json:"pendentes" doc:"Linhas em chave anterior ao começar"`
	Recifrado int      `json:"recifrados" doc:"Linhas regravadas com a chave atual (na simulação, as que seriam)"`
	Falhas    []string `json:"falhas,omitempty" doc:"Linhas que não puderam ser abertas ou foram alteradas durante a execução: apenas id da linha e motivo, nunca o conteúdo"`
}

// Relatorio é o resultado do comando recifrar.
type Relatorio struct {
	Simulado bool               `json:"simulado"`
	Antes    SituacaoCofre      `json:"antes"`
	Colunas  []ResultadoEntrada `json:"colunas"`
	Depois   *SituacaoCofre     `json:"depois,omitempty"`
}

// TotalFalhas soma as linhas que não puderam ser recifradas.
func (r Relatorio) TotalFalhas() int {
	n := 0
	for _, c := range r.Colunas {
		n += len(c.Falhas)
	}
	return n
}

// ChavesAusentesError impede a regravação: há segredos em chave que o ambiente não tem. Nada foi alterado.
type ChavesAusentesError struct{ IDs []int }

func (e *ChavesAusentesError) Error() string {
	ids := make([]string, len(e.IDs))
	for i, id := range e.IDs {
		ids[i] = fmt.Sprint(id)
	}
	chaves := "as chaves de id %s, que não estão no ambiente: informe-as"
	if len(ids) == 1 {
		chaves = "a chave de id %s, que não está no ambiente: informe-a"
	}
	return "há segredos cifrados com " + fmt.Sprintf(chaves, strings.Join(ids, ", ")) + " em NITROUS_FISCAL_KEYS_ANTERIORES (id=base64 de 32 bytes). Nada foi alterado"
}

const loteRecifrar = 200

// Recifrar passa todos os segredos registrados para a chave atual. Idempotente e retomável: só toca linhas cujo id de chave não é o
// atual, cada uma na sua própria instrução (rodar de novo, ou depois de uma interrupção, continua de onde parou). Com simular=true
// não grava nada: confere que cada segredo abre e conta quantos seriam regravados. Se há segredo em chave que o ambiente não tem,
// recusa antes de tocar em qualquer linha. Nunca registra chave nem texto aberto.
func Recifrar(ctx context.Context, pool *pgxpool.Pool, c *Cofre, simular bool) (Relatorio, error) {
	rel := Relatorio{Simulado: simular}
	antes, err := Contar(ctx, pool, c)
	if err != nil {
		return rel, err
	}
	rel.Antes = antes
	if len(antes.Ausentes) > 0 {
		return rel, &ChavesAusentesError{IDs: antes.Ausentes}
	}
	for _, e := range Registro() {
		r, err := recifrarEntrada(ctx, pool, c, e, simular)
		rel.Colunas = append(rel.Colunas, r)
		if err != nil {
			return rel, err
		}
	}
	if !simular {
		d, err := Contar(ctx, pool, c)
		if err != nil {
			return rel, err
		}
		rel.Depois = &d
	}
	return rel, nil
}

func recifrarEntrada(ctx context.Context, pool *pgxpool.Pool, mestre *Cofre, e Entrada, simular bool) (ResultadoEntrada, error) {
	res := ResultadoEntrada{Entrada: e.Nome()}
	// A coluna foi cifrada com a subchave do pacote (Rotulo), não com a chave mestra: abre e regrava com o mesmo cofre derivado.
	c := mestre
	if e.Rotulo != "" {
		d, err := mestre.Derivar(e.Rotulo)
		if err != nil {
			return res, fmt.Errorf("subchave de %s: %w", e.Nome(), err)
		}
		c = d
	}
	col := colunaSegredo(e)
	lidas := append(append([]string{}, e.PK...), e.Extras...)
	sel := make([]string, 0, len(lidas)+1)
	for _, l := range lidas {
		sel = append(sel, `"`+l+`"::text`)
	}
	sel = append(sel, col)
	onde := make([]string, len(e.PK))
	for i, p := range e.PK {
		onde[i] = fmt.Sprintf(`"%s" = $%d`, p, i+3)
	}
	atualiza := fmt.Sprintf(`UPDATE %s SET %s = $1 WHERE %s AND %s = $2`, e.Tabela, col, strings.Join(onde, " AND "), col)
	//janela:ok lote de recifragem com OFFSET fixo, rotina de manutenção sem página de tela
	consulta := fmt.Sprintf(`SELECT %s FROM %s WHERE %s IS NOT NULL AND octet_length(%s) > $1 AND get_byte(%s, $1) <> $2 ORDER BY %s LIMIT %d OFFSET $3`,
		strings.Join(sel, ", "), e.Tabela, col, col, col, `"`+strings.Join(e.PK, `", "`)+`"`, loteRecifrar)

	// x:ok sql: e.Tabela/col vêm do registro fechado de segredos do pacote (entradas de código); prefixo e id em $1/$2
	if err := pool.QueryRow(ctx, fmt.Sprintf(`SELECT count(*) FROM %s WHERE %s IS NOT NULL AND octet_length(%s) > $1 AND get_byte(%s, $1) <> $2`, e.Tabela, col, col, col),
		e.Prefixo, int(c.IDAtual())).Scan(&res.Pendentes); err != nil {
		return res, fmt.Errorf("contar %s: %w", e.Nome(), err)
	}
	pular := 0 // linhas que ficam em chave anterior (falhas); na simulação, também as já conferidas
	for {
		if err := ctx.Err(); err != nil {
			return res, err
		}
		type linha struct {
			l   Linha
			pk  []string
			cif []byte
		}
		var lote []linha
		// x:ok sql: consulta montada do registro fechado de segredos (Tabela/colunas de código); valores em $n
		rows, err := pool.Query(ctx, consulta, e.Prefixo, int(c.IDAtual()), pular)
		if err != nil {
			return res, fmt.Errorf("ler %s: %w", e.Nome(), err)
		}
		for rows.Next() {
			txt := make([]string, len(lidas))
			dest := make([]any, 0, len(lidas)+1)
			for i := range txt {
				dest = append(dest, &txt[i])
			}
			var cif []byte
			dest = append(dest, &cif)
			if err := rows.Scan(dest...); err != nil {
				rows.Close()
				return res, err
			}
			l := Linha{}
			for i, n := range lidas {
				l[n] = txt[i]
			}
			lote = append(lote, linha{l: l, pk: txt[:len(e.PK)], cif: cif})
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return res, err
		}
		if len(lote) == 0 {
			return res, nil
		}
		for _, x := range lote {
			falha := func(motivo string) {
				res.Falhas = append(res.Falhas, fmt.Sprintf("%s: %s", strings.Join(x.pk, "/"), motivo))
				pular++
			}
			interno := x.cif[e.Prefixo:]
			novo, _, err := c.Recifrar(interno, e.Contexto(x.l))
			if err != nil {
				falha(err.Error())
				continue
			}
			if simular {
				res.Recifrado++
				pular++
				continue
			}
			novoCompleto := append(append([]byte{}, x.cif[:e.Prefixo]...), novo...)
			args := []any{novoCompleto, x.cif}
			for _, p := range x.pk {
				args = append(args, p)
			}
			// x:ok sql: atualiza montado do registro fechado de segredos (Tabela/colunas de código); valores em $n
			tag, err := pool.Exec(ctx, atualiza, args...)
			if err != nil {
				return res, fmt.Errorf("gravar %s: %w", e.Nome(), err)
			}
			if tag.RowsAffected() == 0 {
				falha("a linha foi alterada durante a execução; execute novamente")
				continue
			}
			res.Recifrado++
		}
	}
}

// Medidor guarda por pouco tempo a situação dos segredos (a contagem varre as tabelas) e abre o pool administrativo só quando precisa.
type Medidor struct {
	// Cofre é o cofre com as chaves do ambiente. Nos testes, troca-se por um anel de duas chaves.
	Cofre *Cofre
	// Pool devolve o pool que enxerga todas as empresas. Nos testes, o pool de superusuário.
	Pool func(ctx context.Context) (*pgxpool.Pool, error)
	TTL  time.Duration
	Now  func() time.Time

	mu     sync.Mutex
	em     time.Time
	vivo   SituacaoCofre
	erro   error
	aberto *pgxpool.Pool
}

// NovoMedidor mede com o pool administrativo de adminURL, aberto sob demanda (uma conexão, que fecha quando ociosa).
func NovoMedidor(c *Cofre, adminURL string) *Medidor {
	m := &Medidor{Cofre: c, TTL: time.Minute, Now: time.Now}
	m.Pool = func(ctx context.Context) (*pgxpool.Pool, error) {
		if adminURL == "" {
			return nil, ErrSemBanco
		}
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.aberto == nil {
			cfg, err := pgxpool.ParseConfig(adminURL)
			if err != nil {
				return nil, ErrSemBanco
			}
			cfg.MaxConns, cfg.MinConns, cfg.MaxConnIdleTime = 1, 0, time.Minute
			p, err := pgxpool.NewWithConfig(ctx, cfg)
			if err != nil {
				return nil, ErrSemBanco
			}
			m.aberto = p
		}
		return m.aberto, nil
	}
	return m
}

// Situacao devolve a contagem, repetindo a última por TTL. Um cofre ausente (sem chave) dá ErrNaoConfigurado.
func (m *Medidor) Situacao(ctx context.Context) (SituacaoCofre, error) {
	if m == nil || m.Cofre == nil {
		return SituacaoCofre{}, ErrNaoConfigurado
	}
	m.mu.Lock()
	if !m.em.IsZero() && m.Now().Sub(m.em) < m.TTL {
		s, err := m.vivo, m.erro
		m.mu.Unlock()
		return s, err
	}
	m.mu.Unlock()
	var s SituacaoCofre
	p, err := m.Pool(ctx)
	if err == nil {
		s, err = Contar(ctx, p, m.Cofre)
	}
	m.mu.Lock()
	m.em, m.vivo, m.erro = m.Now(), s, err
	m.mu.Unlock()
	return s, err
}
