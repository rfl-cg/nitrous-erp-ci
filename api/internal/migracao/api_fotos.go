package migracao

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/itens"
	gc "nitrous/api/internal/migracao/gestaoclick"
	"nitrous/api/internal/platform/token"
)

// Fotos dos produtos (gestaoclick-63): recurso à parte, escolhido ou não, e retomável. Cada foto é baixada pelo cliente seguro
// contra SSRF (platform/rede) e gravada pelo mesmo caminho da tela do produto (itens.EnviarFoto), fora da transação da página. O mapa
// de ids (produto + endereço) faz rodar de novo não duplicar, e a falha de uma foto vai para o relatório sem parar as outras.

const recursoFotos = "fotos"

// PermitirFotosLocais libera endereços locais e sem TLS no download das fotos (só fora da produção: testes).
func (s *Service) PermitirFotosLocais(sim bool) { s.gc.fotosLocais = sim }

func chaveFoto(produto, endereco string) string {
	return produto + "|" + token.HashHexDe([]byte(endereco))[:24]
}

// fotosDe devolve o produto e os endereços de foto de um registro de /produtos.
func fotosDe(raw json.RawMessage) (id, nome string, fotos []string) {
	var p gc.Produto
	if gc.Decodificar(raw, &p) != nil {
		return "", "", nil
	}
	for _, f := range p.Fotos {
		if f != "" {
			fotos = append(fotos, f.S())
		}
	}
	return p.ID.S(), p.Nome.S(), fotos
}

// contarFotos conta as fotos diferentes (o produto das duas lojas tem as mesmas).
func contarFotos(ctx context.Context, cli *gc.Cliente, d defRecurso, us []unidadeGC) (int, error) {
	vistas := map[string]bool{}
	_, err := lerUnidades(ctx, cli, d, us, func(_ unidadeGC, raw json.RawMessage) {
		id, _, fotos := fotosDe(raw)
		for _, f := range fotos {
			vistas[chaveFoto(id, f)] = true
		}
	})
	return len(vistas), err
}

// processarFotos grava as fotos de uma página de produtos. Cada foto é independente: não há transação de página.
func (r *rodada) processarFotos(ctx context.Context, d defRecurso, u unidadeGC, itensGC []json.RawMessage) (contagemGC, []ErroGC, error) {
	c, erros := contagemGC{}, []ErroGC{}
	for _, raw := range itensGC {
		id, nome, fotos := fotosDe(raw)
		if id == "" || len(fotos) == 0 {
			continue
		}
		var produto uuid.UUID
		var achou bool
		if err := r.s.db.Tx(ctx, func(tx pgx.Tx) error {
			var err error
			produto, achou, err = r.idDe(ctx, tx, "produtos", id)
			return err
		}); err != nil {
			return c, erros, err
		}
		for _, f := range fotos {
			chave := chaveFoto(id, f)
			if r.fotosVistas[chave] {
				continue // a mesma foto na outra loja
			}
			r.fotosVistas[chave] = true
			c.lidos++
			falhou := func(err error) {
				c.erros++
				erros = append(erros, r.erroDeRegistro(ctx, d, u, id, nome, err)...)
			}
			if !achou {
				c.aguardam++
				falhou(errDependencia{"Produto ainda não migrado: migre os produtos antes das fotos."})
				continue
			}
			var feita, editado bool
			if err := r.s.db.Tx(ctx, func(tx pgx.Tx) error {
				var err error
				if _, feita, err = r.idDe(ctx, tx, recursoFotos, chave); err != nil || feita {
					return err
				}
				editado, err = r.editado(ctx, tx, produto)
				return err
			}); err != nil {
				return c, erros, err
			}
			if feita {
				c.ignorados++
				continue
			}
			arquivo, data, err := gc.BaixarFoto(ctx, f, r.s.gc.fotosLocais, cadastros.MaxAnexo)
			if err != nil {
				falhou(err)
				continue
			}
			// o mapa entra na mesma transação da foto: rodar de novo (ou retomar) não duplica
			if _, err := r.s.it.EnviarFotoCom(ctx, itens.Produto, produto, arquivo, data, nil, func(tx pgx.Tx, foto uuid.UUID) error {
				if _, err := tx.Exec(ctx, `INSERT INTO migracao_gc_ids (tenant_id, recurso, externo_id, nitrous_id, execucao_id) VALUES (app_tenant(), $1, $2, $3, $4)
					ON CONFLICT (tenant_id, recurso, externo_id) DO NOTHING`, recursoFotos, chave, foto, r.execID); err != nil || editado {
					return err
				}
				return r.marcar(ctx, tx, produto)
			}); err != nil {
				falhou(err)
				continue
			}
			c.criados++
		}
	}
	return c, erros, nil
}
