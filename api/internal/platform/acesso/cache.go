package acesso

import (
	"container/list"
	"slices"
	"sync"
	"time"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/authctx"
)

// TamanhoCache é o limite de políticas compiladas guardadas por instância (spec §6.5).
const TamanhoCache = 20000

type chaveCache struct {
	tenant, sujeito uuid.UUID
	tipo            string
	pv, av          int64
	// impressão digital da lista de concessões: enquanto a política vier do grupo (modo compatível), ela também invalida o cache,
	// de modo que um grupo editado sem subir a versão nunca serve a lista velha. A comparação completa na leitura elimina colisão.
	fp, fn uint64 // fn: a impressão das negações (PERM-22)
	// impressão dos modos por módulo (vazia na empresa que nunca mexeu): o principal montado à mão, sem versão, não reaproveita
	// a compilada de outro modo.
	modos string
}

type entradaCache struct {
	chave chaveCache
	c     *Compilada
}

// lru é um cache LRU simples e seguro para uso concorrente. Entre instâncias não há nada a sincronizar: a versão vem do banco.
type lru struct {
	mu  sync.Mutex
	max int
	ll  *list.List
	m   map[chaveCache]*list.Element
}

func novoLRU(max int) *lru {
	return &lru{max: max, ll: list.New(), m: make(map[chaveCache]*list.Element)}
}

var cache = novoLRU(TamanhoCache)

func impressao(perms []string) uint64 {
	h := uint64(14695981039346656037)
	for _, s := range perms {
		for i := 0; i < len(s); i++ {
			h ^= uint64(s[i])
			h *= 1099511628211
		}
		h ^= 0xff
		h *= 1099511628211
	}
	return h ^ uint64(len(perms))
}

func chaveDe(p authctx.Principal) chaveCache {
	sujeito := p.UserID
	switch p.Tipo {
	case "chave_api":
		sujeito = p.APIKeyID
	case "contador":
		sujeito = p.ContadorID
	}
	return chaveCache{tenant: p.TenantID, sujeito: sujeito, tipo: p.Tipo, pv: p.PoliticaVersao, av: p.AcessoVersao, fp: impressao(p.Perms), fn: impressao(p.PermsNega), modos: impressaoModos(p.AcessoModos)}
}

// obter devolve a compilada do principal, compilando (e guardando) na falta ou quando a lista de concessões mudou.
func (l *lru) obter(p authctx.Principal) *Compilada {
	k := chaveDe(p)
	l.mu.Lock()
	if e, ok := l.m[k]; ok {
		c := e.Value.(*entradaCache).c
		if slices.Equal(c.fonte, p.Perms) && slices.Equal(c.negaFonte, p.PermsNega) {
			l.ll.MoveToFront(e)
			l.mu.Unlock()
			cacheAcertos.Add(1)
			return c
		}
		cacheVersoes.Add(1) // a chave existe, mas a lista de concessões mudou
	} else {
		cacheFaltas.Add(1)
	}
	l.mu.Unlock()
	t0 := time.Now()
	c := Compilar(PoliticaDe(p))
	compilarHist.Observar(time.Since(t0).Nanoseconds())
	l.mu.Lock()
	if e, ok := l.m[k]; ok {
		e.Value.(*entradaCache).c = c
		l.ll.MoveToFront(e)
	} else {
		l.m[k] = l.ll.PushFront(&entradaCache{chave: k, c: c})
		for l.ll.Len() > l.max {
			old := l.ll.Back()
			l.ll.Remove(old)
			delete(l.m, old.Value.(*entradaCache).chave)
		}
	}
	l.mu.Unlock()
	return c
}

// Anexar devolve o principal com a política compilada (do cache, pela versão) anexada. O iam chama ao autenticar.
// ATENÇÃO: p.Perms passa a ser a lista compartilhada da compilada (entre requisições): nunca altere seus elementos no lugar;
// para derivar outra lista, copie (append sobre ela já realoca, pois a capacidade é igual ao tamanho).
func Anexar(p authctx.Principal) authctx.Principal {
	c := cache.obter(p)
	if f, ok := p.PerfilIA.(*PerfilIA); ok && f != nil {
		local := *c
		local.PerfilIA = f
		c = &local
	}
	p.Politica = c
	if len(p.PermsNega) > 0 {
		p.PermsNega = c.negaFonte
	}
	if len(p.Perms) > 0 {
		p.Perms = c.fonte // mesma lista (imutável, sem capacidade sobrando): a conferência de identidade em compiladaDe passa sem custo
	}
	return p
}

// LimparCache esvazia o cache (testes).
func LimparCache() {
	cache.mu.Lock()
	cache.ll.Init()
	cache.m = make(map[chaveCache]*list.Element)
	cache.mu.Unlock()
}

// TamanhoAtual diz quantas políticas há no cache (testes e métricas).
func TamanhoAtual() int {
	cache.mu.Lock()
	defer cache.mu.Unlock()
	return cache.ll.Len()
}
