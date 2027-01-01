package vendas

// CRM-G12 (parte P): modelo de proposta por empresa. A capa, as fotos dos produtos e o texto de condições são ligados em
// Configurações de vendas (ConfigVendas) e saem no MESMO documento do orçamento (link do cliente, impressão A4 e PDF): um só caminho,
// o `publico()`. As fotos reaproveitam as miniaturas do catálogo de campo (platform/miniatura e o cache de campo_foto.go).

import (
	"context"
	"encoding/base64"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/miniatura"
)

const (
	larguraFotoProposta = 320
	maxFotosProposta    = 40
)

// modeloProposta devolve o modelo de proposta ligado na configuração (nil quando nada está ligado).
func modeloProposta(cfg ConfigVendas) *PropostaModelo {
	if !cfg.PropostaCapa && cfg.PropostaCondicoes == "" {
		return nil
	}
	titulo := cfg.PropostaCapaTitulo
	if titulo == "" {
		titulo = "Proposta comercial"
	}
	return &PropostaModelo{Capa: cfg.PropostaCapa, CapaTitulo: titulo, CapaTexto: cfg.PropostaCapaTexto, Condicoes: cfg.PropostaCondicoes}
}

// fotosProposta devolve, por linha do documento, a foto principal em miniatura (data URI JPEG). A linha usa a foto do próprio item e,
// na falta dela, a do produto pai (variação). Foto ausente ou ilegível não derruba o documento.
func (s *Service) fotosProposta(ctx context.Context, tx pgx.Tx, itens []PedidoItem) []string {
	out := make([]string, len(itens))
	if s.arquivos == nil || len(itens) == 0 {
		return out
	}
	var ids []uuid.UUID
	for _, it := range itens {
		ids = append(ids, it.ItemID)
		if it.PaiID != nil {
			ids = append(ids, *it.PaiID)
		}
	}
	rows, err := tx.Query(ctx, `SELECT DISTINCT ON (a.entidade_id) a.entidade_id, a.id, a.storage_key
		FROM anexos a WHERE a.entidade IN ('produto:foto', 'servico:foto') AND a.entidade_id = ANY($1)
		ORDER BY a.entidade_id, a.ordem, a.created_at`, ids)
	if err != nil {
		slog.WarnContext(ctx, "proposta: fotos", "err", err)
		return out
	}
	type foto struct {
		id  uuid.UUID
		key string
	}
	porItem := map[uuid.UUID]foto{}
	for rows.Next() {
		var item uuid.UUID
		var f foto
		if err := rows.Scan(&item, &f.id, &f.key); err != nil {
			rows.Close()
			return out
		}
		porItem[item] = f
	}
	rows.Close()
	if rows.Err() != nil {
		return out
	}
	feitas := map[uuid.UUID]string{}
	n := 0
	for i, it := range itens {
		f, ok := porItem[it.ItemID]
		if !ok && it.PaiID != nil {
			f, ok = porItem[*it.PaiID]
		}
		if !ok {
			continue
		}
		if uri, ja := feitas[f.id]; ja {
			out[i] = uri
			continue
		}
		if n >= maxFotosProposta {
			break
		}
		n++
		chave := fmt.Sprintf(`"%s-%d"`, f.id, miniatura.Largura(larguraFotoProposta))
		m, ok := cacheMiniaturas.get(chave)
		if !ok {
			b, err := s.arquivos.Get(ctx, f.key)
			if err != nil {
				continue
			}
			if m, err = miniatura.Gerar(b, miniatura.Largura(larguraFotoProposta)); err != nil {
				continue
			}
			cacheMiniaturas.put(chave, m)
		}
		uri := "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(m)
		feitas[f.id] = uri
		out[i] = uri
	}
	return out
}
