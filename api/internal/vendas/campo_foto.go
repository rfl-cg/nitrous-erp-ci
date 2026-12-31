package vendas

import (
	"container/list"
	"context"
	"fmt"
	"sync"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/miniatura"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/storage"
)

// Miniatura da foto do produto para o catálogo de campo (VC-03). O catálogo já traz `foto_id`; esta rota devolve a mesma
// imagem em tamanho de lista (160 px por padrão), bem menor que o anexo original, com cache longo (o anexo não muda:
// foto nova é outro id). O cache offline do aparelho fica para o VC-08.

type FotoCampoOut struct {
	Status       int
	ContentType  string `header:"Content-Type"`
	CacheControl string `header:"Cache-Control"`
	ETag         string `header:"ETag"`
	Body         []byte
}

// cacheMiniaturas guarda as últimas miniaturas geradas (chave = anexo + largura), com teto de itens e de bytes. Só é consultado
// depois de a permissão e a empresa do anexo serem conferidas no banco (o RLS), então um id de outra empresa nunca chega a ele.
var cacheMiniaturas = novoCacheMini(300, 24<<20)

type cacheMini struct {
	mu                sync.Mutex
	maxItens, maxByte int
	bytes             int
	ll                *list.List
	m                 map[string]*list.Element
}

type entradaMini struct {
	chave string
	b     []byte
}

func novoCacheMini(maxItens, maxByte int) *cacheMini {
	return &cacheMini{maxItens: maxItens, maxByte: maxByte, ll: list.New(), m: map[string]*list.Element{}}
}

func (c *cacheMini) get(chave string) ([]byte, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if e, ok := c.m[chave]; ok {
		c.ll.MoveToFront(e)
		return e.Value.(*entradaMini).b, true
	}
	return nil, false
}

func (c *cacheMini) put(chave string, b []byte) {
	if len(b) > c.maxByte/4 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.m[chave]; ok {
		return
	}
	c.m[chave] = c.ll.PushFront(&entradaMini{chave, b})
	c.bytes += len(b)
	for c.ll.Len() > c.maxItens || c.bytes > c.maxByte {
		e := c.ll.Back()
		en := e.Value.(*entradaMini)
		c.ll.Remove(e)
		delete(c.m, en.chave)
		c.bytes -= len(en.b)
	}
}

// verFotoDoItem: a miniatura vale para quem vê o cadastro do item ou uma tela em que ele aparece como linha (a linha de produto sempre
// tem foto, docs/DESIGN-UI.md §2). É só a imagem reduzida: preço, custo e saldo seguem nas permissões de cada tela.
const verFotoDoItem = "vendas.orcamentos.ver|vendas.vendas.ver|vendas.devolucoes.ver|vendas.entregas.ver|itens.produtos.ver|itens.servicos.ver|" +
	"itens.promocoes.ver|estoque.movimentacoes.ver|estoque.ajustes.ver|estoque.transferencias.ver|estoque.cotacoes.ver|estoque.compras.ver|" +
	"estoque.contagens.ver|estoque.contagens.contar|fiscal.notas.ver|fiscal.compras.ver|canais.ver|canais.anuncios.ver|canais.pedidos.ver|marketing.promocoes.ver|" +
	"relatorios.vendas.ver|relatorios.estoque.ver|" +
	"precos.concorrentes.ver|vendas.auxiliares.ver|itens.auxiliares.ver|rotas.visitar|rotas.ver|rotas.editar"

// verFotoDaPergunta: quem só responde perguntas de comprador vê a miniatura de lista, e só dos produtos que têm pergunta numa loja sua.
const (
	verFotoDaPergunta     = "canais.perguntas.ver"
	larguraFotoDaPergunta = 160
)

// MiniaturaFoto devolve a foto do item reduzida a no máximo w pixels. Só serve foto de produto ou serviço da empresa
// (o RLS confere a empresa) a quem tem uma das permissões de verFotoDoItem (ou, limitado, verFotoDaPergunta). O ETag vem do anexo e da
// largura (o anexo não muda), então quem já tem a imagem (ifNoneMatch igual) recebe só o ETag, sem ler nem reduzir o arquivo
// (corpo nulo = «não mudou»). As reduzidas ficam num cache pequeno em memória.
func (s *Service) MiniaturaFoto(ctx context.Context, st storage.Storage, id uuid.UUID, w int, ifNoneMatch string) ([]byte, string, error) {
	if err := perms.Require(ctx, verFotoDoItem+"|"+verFotoDaPergunta); err != nil {
		return nil, "", err
	}
	soPerguntas := !acesso.PodeAcao(ctx, verFotoDoItem)
	if soPerguntas {
		w = min(miniatura.Largura(w), larguraFotoDaPergunta)
	}
	var key string
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if soPerguntas {
			if err := conferirFotoDaPergunta(ctx, tx, id); err != nil {
				return err
			}
		}
		err := tx.QueryRow(ctx, `SELECT a.storage_key FROM anexos a JOIN itens i ON i.id = a.entidade_id AND i.deleted_at IS NULL
			WHERE a.id = $1 AND a.entidade IN ('produto:foto', 'servico:foto')`, id).Scan(&key)
		if err == pgx.ErrNoRows {
			return apperr.NotFound("Foto")
		}
		return err
	})
	if err != nil {
		return nil, "", err
	}
	return ServirMiniatura(ctx, st, id, key, w, ifNoneMatch)
}

// conferirFotoDaPergunta: a foto é de um produto (ou do pai da variação) ligado a um anúncio que tem pergunta, numa loja que a pessoa vê.
// Fora disso a resposta é a mesma de uma foto que não existe.
func conferirFotoDaPergunta(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	lojas, restrito, err := perms.Restrito(ctx, tx)
	if err != nil {
		return err
	}
	var tem bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM anexos f JOIN itens x ON x.id = f.entidade_id OR x.pai_id = f.entidade_id
		JOIN mkt_anuncios a ON a.item_id = x.id
		JOIN mkt_perguntas q ON q.conta_id = a.conta_id AND q.ext_anuncio_id = a.ext_id
		JOIN mkt_contas c ON c.id = q.conta_id AND c.situacao <> 'desconectada'
		WHERE f.id = $1 AND (NOT $2 OR c.loja_id = ANY($3)))`, id, restrito, lojas).Scan(&tem); err != nil {
		return err
	}
	if !tem {
		return apperr.NotFound("Foto")
	}
	return nil
}

// maxBytesFoto é o teto de uma foto lida para virar miniatura (o envio já limita a 5 MB).
const maxBytesFoto = 5 << 20

// ServirMiniatura reduz o anexo (chave de armazenamento já conferida pelo chamador: permissão ou token público, e empresa) com o
// mesmo ETag e o mesmo cache em memória do catálogo de campo. Corpo nulo = «não mudou». O catálogo público (CAT-01) reaproveita.
func ServirMiniatura(ctx context.Context, st storage.Storage, id uuid.UUID, key string, w int, ifNoneMatch string) ([]byte, string, error) {
	w = miniatura.Largura(w)
	etag := fmt.Sprintf(`"%s-%d"`, id, w)
	if ifNoneMatch == etag {
		return nil, etag, nil
	}
	if m, ok := cacheMiniaturas.get(etag); ok {
		return m, etag, nil
	}
	b, err := st.Get(ctx, key)
	if err != nil {
		return nil, "", apperr.NotFound("Foto")
	}
	if len(b) > maxBytesFoto {
		return nil, "", apperr.InvalidMsg("Imagem grande demais para a miniatura.")
	}
	m, err := miniatura.Gerar(b, w)
	if err != nil {
		return nil, "", apperr.InvalidMsg("Não foi possível gerar a miniatura desta imagem.")
	}
	cacheMiniaturas.put(etag, m)
	return m, etag, nil
}
