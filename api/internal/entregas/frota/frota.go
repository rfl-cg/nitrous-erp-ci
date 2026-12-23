// Package frota é a leitura única do veículo de entrega (ENT-02, entrega_veiculos) com o entregador padrão, usada pelo cadastro
// (entregas) e pelo MDF-e (fiscal/notas). Só lê: permissão e gravação ficam com quem chama.
package frota

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Veiculo é a linha lida. EntregadorCPF é dado pessoal: só quem precisa dele o repassa.
type Veiculo struct {
	ID                                 uuid.UUID
	Placa, Descricao                   string
	EntregadorID                       *uuid.UUID
	EntregadorNome, EntregadorCPF      string
	Ativo                              bool
	AtualizadoEm                       time.Time
	UF, RENAVAM, RNTRC                 string
	TaraKG, CapacidadeKG, CapacidadeM3 int
	TipoRodado, TipoCarroceria         string
	Reboque                            bool
}

const consulta = `SELECT v.id, v.placa, v.descricao, v.entregador_id, coalesce(f.nome, ''), coalesce(f.cpf, ''), v.ativo, v.updated_at, v.uf, v.renavam, v.rntrc, v.tara_kg, v.capacidade_kg, v.capacidade_m3, v.tipo_rodado, v.tipo_carroceria, v.reboque
	FROM entrega_veiculos v LEFT JOIN funcionarios f ON f.id = v.entregador_id WHERE v.deleted_at IS NULL`

// Listar devolve os veículos não excluídos. resto é SQL fixo do chamador (filtro «AND …» e ORDER BY), nunca texto de usuário.
func Listar(ctx context.Context, tx pgx.Tx, resto string, args ...any) ([]Veiculo, error) {
	// x:ok sql: consulta é constante; resto é literal dos chamadores (ordem e filtro fixos), valores em args
	rows, err := tx.Query(ctx, consulta+` `+resto, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Veiculo{}
	for rows.Next() {
		var v Veiculo
		if err := rows.Scan(&v.ID, &v.Placa, &v.Descricao, &v.EntregadorID, &v.EntregadorNome, &v.EntregadorCPF, &v.Ativo, &v.AtualizadoEm, &v.UF, &v.RENAVAM, &v.RNTRC, &v.TaraKG, &v.CapacidadeKG, &v.CapacidadeM3, &v.TipoRodado, &v.TipoCarroceria, &v.Reboque); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
