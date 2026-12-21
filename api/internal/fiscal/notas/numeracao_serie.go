package notas

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// X-53: o contador de NF-e e NFC-e é por (loja, modelo, série, ambiente), na tabela fiscal_numeracoes. Trocar a série ou o ambiente
// da configuração muda só qual contador está em uso; nenhum outro contador é tocado, e voltar à série antiga retoma de onde parou.

// NumeracaoSerie é o último número usado de uma série.
type NumeracaoSerie struct {
	Modelo   int   `json:"modelo" enum:"55,65"`
	Serie    int   `json:"serie"`
	Ambiente int   `json:"ambiente" enum:"1,2"`
	Ultimo   int64 `json:"ultimo"`
}

// ultimoDe devolve o último número da série (0 se a série nunca foi usada).
func ultimoDe(ctx context.Context, tx pgx.Tx, loja uuid.UUID, modelo, serie, ambiente int) (int64, error) {
	var u int64
	err := tx.QueryRow(ctx, `SELECT coalesce((SELECT ultimo FROM fiscal_numeracoes WHERE loja_id=$1 AND modelo=$2 AND serie=$3 AND ambiente=$4), 0)`,
		loja, modelo, serie, ambiente).Scan(&u)
	return u, err
}

// definirUltimo grava o último número da série, para cima ou para baixo (quem chama confere as regras).
func definirUltimo(ctx context.Context, tx pgx.Tx, loja uuid.UUID, modelo, serie, ambiente int, ultimo int64) error {
	_, err := tx.Exec(ctx, `INSERT INTO fiscal_numeracoes (tenant_id, loja_id, modelo, serie, ambiente, ultimo) VALUES (app_tenant(), $1, $2, $3, $4, $5)
		ON CONFLICT (tenant_id, loja_id, modelo, serie, ambiente) DO UPDATE SET ultimo = $5, updated_at = now()`, loja, modelo, serie, ambiente, ultimo)
	return err
}

// elevarUltimo sobe o contador da série até pelo menos ultimo (nunca baixa).
func elevarUltimo(ctx context.Context, tx pgx.Tx, loja uuid.UUID, modelo, serie, ambiente int, ultimo int64) error {
	_, err := tx.Exec(ctx, `INSERT INTO fiscal_numeracoes (tenant_id, loja_id, modelo, serie, ambiente, ultimo) VALUES (app_tenant(), $1, $2, $3, $4, $5)
		ON CONFLICT (tenant_id, loja_id, modelo, serie, ambiente) DO UPDATE SET ultimo = greatest(fiscal_numeracoes.ultimo, $5), updated_at = now()`,
		loja, modelo, serie, ambiente, ultimo)
	return err
}

// avancarUltimo soma 1 ao contador da série e devolve o novo valor.
func avancarUltimo(ctx context.Context, tx pgx.Tx, loja uuid.UUID, modelo, serie, ambiente int) (int64, error) {
	var n int64
	err := tx.QueryRow(ctx, `INSERT INTO fiscal_numeracoes (tenant_id, loja_id, modelo, serie, ambiente, ultimo) VALUES (app_tenant(), $1, $2, $3, $4, 1)
		ON CONFLICT (tenant_id, loja_id, modelo, serie, ambiente) DO UPDATE SET ultimo = fiscal_numeracoes.ultimo + 1, updated_at = now() RETURNING ultimo`,
		loja, modelo, serie, ambiente).Scan(&n)
	return n, err
}

// devolverUltimo desfaz o último número da série, se for o numero informado.
func devolverUltimo(ctx context.Context, tx pgx.Tx, loja uuid.UUID, modelo, serie, ambiente int, numero int64) error {
	_, err := tx.Exec(ctx, `UPDATE fiscal_numeracoes SET ultimo = ultimo - 1, updated_at = now()
		WHERE loja_id=$1 AND modelo=$2 AND serie=$3 AND ambiente=$4 AND ultimo=$5 AND ultimo > 0`, loja, modelo, serie, ambiente, numero)
	return err
}

// maiorNumeroUsado é o maior número que a série já tem: nota (inclusive rascunho e rejeitada), faixa inutilizada ou número tomado
// por outra chave na SEFAZ. O último número da série não pode ficar abaixo dele.
func maiorNumeroUsado(ctx context.Context, tx pgx.Tx, loja uuid.UUID, modelo, serie, ambiente int) (int64, error) {
	var m int64
	err := tx.QueryRow(ctx, `SELECT greatest(
		coalesce((SELECT max(numero) FROM notas_fiscais WHERE loja_id=$1 AND modelo=$2 AND serie=$3 AND ambiente=$4 AND deleted_at IS NULL AND origem <> 'importada'), 0),
		coalesce((SELECT max(numero_final) FROM fiscal_inutilizacoes WHERE loja_id=$1 AND modelo=$2 AND serie=$3 AND ambiente=$4 AND status='homologada'), 0),
		coalesce((SELECT max((a.dados->>'numero')::bigint) FROM notas_fiscais n JOIN audit_log a ON a.tenant_id = n.tenant_id AND a.entidade = 'nota_fiscal' AND a.entidade_id = n.id
			WHERE n.loja_id=$1 AND n.modelo=$2 AND a.acao IN ('conciliada_desistida', 'numero_em_uso_sefaz') AND a.dados->>'serie' = $3::int::text
			AND (a.dados->>'ambiente' IS NULL OR a.dados->>'ambiente' = $4::int::text)), 0))`,
		loja, modelo, serie, ambiente).Scan(&m)
	return m, err
}

// aplicarUltimoConfig grava o «último número» enviado na configuração para a série e o ambiente escolhidos.
//   - Igual ao original carregado na tela: o usuário não mexeu; nada muda (a tela pode ter trazido o valor de outra série ou ambiente).
//   - Sem original (cliente de API que não o envia): só sobe; um valor menor é ignorado.
//   - Alterado pelo usuário: sobe sempre; baixa só se nenhuma nota, inutilização ou número consumido da série passar do valor.
func aplicarUltimoConfig(ctx context.Context, tx pgx.Tx, loja uuid.UUID, modelo, serie, ambiente int, enviado int64, original *int64) (map[string]string, error) {
	atual, err := ultimoDe(ctx, tx, loja, modelo, serie, ambiente)
	if err != nil {
		return nil, err
	}
	campo := "nfe.ultimo"
	if modelo == NFCe {
		campo = "nfce.ultimo"
	}
	if original != nil && enviado == *original {
		return nil, elevarUltimo(ctx, tx, loja, modelo, serie, ambiente, atual) // cria a linha da série, sem mudar o valor
	}
	if enviado >= atual {
		return nil, definirUltimo(ctx, tx, loja, modelo, serie, ambiente, enviado)
	}
	if original == nil {
		return nil, nil
	}
	usado, err := maiorNumeroUsado(ctx, tx, loja, modelo, serie, ambiente)
	if err != nil {
		return nil, err
	}
	if enviado < usado {
		return map[string]string{campo: fmt.Sprintf("O último número não pode ser menor que %d: já existe nota, inutilização ou número usado até esse valor na série %d.", usado, serie)}, nil
	}
	return nil, definirUltimo(ctx, tx, loja, modelo, serie, ambiente, enviado)
}

// preencherNumeracao lê os contadores da loja e preenche a configuração: o da série configurada em cada modelo e a lista completa.
func preencherNumeracao(ctx context.Context, tx pgx.Tx, loja uuid.UUID, c *FiscalConfig) error {
	rows, err := tx.Query(ctx, `SELECT modelo::int, serie, ambiente::int, ultimo FROM fiscal_numeracoes WHERE loja_id=$1 ORDER BY modelo, serie, ambiente`, loja)
	if err != nil {
		return err
	}
	defer rows.Close()
	c.Numeracoes = []NumeracaoSerie{}
	for rows.Next() {
		var n NumeracaoSerie
		if err := rows.Scan(&n.Modelo, &n.Serie, &n.Ambiente, &n.Ultimo); err != nil {
			return err
		}
		c.Numeracoes = append(c.Numeracoes, n)
		switch {
		case n.Modelo == NFe && n.Serie == c.NFe.Serie && n.Ambiente == 1:
			c.Numeracao.NFeProducao = n.Ultimo
		case n.Modelo == NFe && n.Serie == c.NFe.Serie && n.Ambiente == 2:
			c.Numeracao.NFeHomologacao = n.Ultimo
		case n.Modelo == NFCe && n.Serie == c.NFCe.Serie && n.Ambiente == 1:
			c.Numeracao.NFCeProducao = n.Ultimo
		case n.Modelo == NFCe && n.Serie == c.NFCe.Serie && n.Ambiente == 2:
			c.Numeracao.NFCeHomologacao = n.Ultimo
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	c.NFe.Ultimo = c.Numeracao.NFeProducao
	if c.NFe.Ambiente == 2 {
		c.NFe.Ultimo = c.Numeracao.NFeHomologacao
	}
	c.NFCe.Ultimo = c.Numeracao.NFCeProducao
	if c.NFCe.Ambiente == 2 {
		c.NFCe.Ultimo = c.Numeracao.NFCeHomologacao
	}
	return nil
}
