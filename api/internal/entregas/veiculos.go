package entregas

// ENT-02: cadastro dos veículos das entregas (placa, descrição e entregador padrão). O entregador é o mesmo funcionário das cargas.

import (
	"context"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/entregas/frota"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/perms"
)

var rePlaca = regexp.MustCompile(`^[A-Z]{3}[0-9][A-Z0-9][0-9]{2}$`)

type VeiculoEntrega struct {
	ID             uuid.UUID  `json:"id"`
	Placa          string     `json:"placa" doc:"Sem hífen, maiúscula (padrão antigo ABC1234 ou Mercosul ABC1D23)"`
	Descricao      string     `json:"descricao"`
	EntregadorID   *uuid.UUID `json:"entregador_id" doc:"Funcionário que costuma dirigir o veículo"`
	EntregadorNome string     `json:"entregador_nome"`
	Ativo          bool       `json:"ativo"`
	AtualizadoEm   time.Time  `json:"atualizado_em"`
	// Dados fiscais do MDF-e (MDFE-01), todos opcionais no cadastro; a emissão do manifesto confere.
	UF             string `json:"uf" doc:"UF do licenciamento"`
	RENAVAM        string `json:"renavam" doc:"9 a 11 dígitos"`
	RNTRC          string `json:"rntrc" doc:"RNTRC do transportador, 8 dígitos; opcional para carga própria"`
	TaraKG         int    `json:"tara_kg"`
	CapacidadeKG   int    `json:"capacidade_kg"`
	CapacidadeM3   int    `json:"capacidade_m3"`
	TipoRodado     string `json:"tipo_rodado" enum:"01,02,03,04,05,06" doc:"01 truck, 02 toco, 03 cavalo mecânico, 04 van, 05 utilitário, 06 outros"`
	TipoCarroceria string `json:"tipo_carroceria" enum:"00,01,02,03,04,05" doc:"00 não aplicável, 01 aberta, 02 fechada/baú, 03 graneleira, 04 porta-contêiner, 05 sider"`
	Reboque        bool   `json:"reboque" doc:"Veículo que só entra como reboque do MDF-e (sem tração)"`
}

type ListaVeiculosEntrega struct {
	Items []VeiculoEntrega `json:"items"`
}

type VeiculoEntregaInput struct {
	Placa        string     `json:"placa" minLength:"7" maxLength:"8" doc:"Aceita com ou sem hífen"`
	Descricao    string     `json:"descricao,omitempty" required:"false" maxLength:"120" doc:"Ex.: Fiorino branca, Moto 150"`
	EntregadorID *uuid.UUID `json:"entregador_id,omitempty" required:"false" doc:"Entregador padrão (funcionário ativo)"`
	Ativo        *bool      `json:"ativo,omitempty" required:"false" doc:"Padrão: ativo"`
	// Dados fiscais do MDF-e (opcionais)
	UF             string `json:"uf,omitempty" required:"false" maxLength:"2" doc:"MDF-e: UF de licenciamento do veículo"`
	RENAVAM        string `json:"renavam,omitempty" required:"false" maxLength:"11" doc:"MDF-e: RENAVAM, 9 a 11 dígitos"`
	RNTRC          string `json:"rntrc,omitempty" required:"false" maxLength:"8" doc:"MDF-e: RNTRC do transportador, 8 dígitos"`
	TaraKG         int    `json:"tara_kg,omitempty" required:"false" minimum:"0" maximum:"999999" doc:"MDF-e: tara do veículo em kg"`
	CapacidadeKG   int    `json:"capacidade_kg,omitempty" required:"false" minimum:"0" maximum:"999999" doc:"MDF-e: capacidade de carga em kg"`
	CapacidadeM3   int    `json:"capacidade_m3,omitempty" required:"false" minimum:"0" maximum:"999" doc:"MDF-e: capacidade em m³"`
	TipoRodado     string `json:"tipo_rodado,omitempty" required:"false" enum:"01,02,03,04,05,06," doc:"MDF-e: tipo de rodado. Valores: 01 truck, 02 toco, 03 cavalo mecânico, 04 van, 05 utilitário (padrão), 06 outros"`
	TipoCarroceria string `json:"tipo_carroceria,omitempty" required:"false" enum:"00,01,02,03,04,05," doc:"MDF-e: tipo de carroceria. Valores: 00 não aplicável, 01 aberta, 02 fechada/baú (padrão), 03 graneleira, 04 porta-container, 05 sider"`
	Reboque        bool   `json:"reboque,omitempty" required:"false" doc:"MDF-e: o veículo é um reboque (não tração)"`
}

// lerVeiculos lê pela consulta única (frota.Listar); resto é o filtro e a ordem.
func lerVeiculos(ctx context.Context, tx pgx.Tx, resto string, args ...any) ([]VeiculoEntrega, error) {
	vs, err := frota.Listar(ctx, tx, resto, args...)
	if err != nil {
		return nil, err
	}
	out := make([]VeiculoEntrega, 0, len(vs))
	for _, v := range vs {
		out = append(out, VeiculoEntrega{ID: v.ID, Placa: v.Placa, Descricao: v.Descricao, EntregadorID: v.EntregadorID, EntregadorNome: v.EntregadorNome,
			Ativo: v.Ativo, AtualizadoEm: v.AtualizadoEm, UF: v.UF, RENAVAM: v.RENAVAM, RNTRC: v.RNTRC, TaraKG: v.TaraKG, CapacidadeKG: v.CapacidadeKG,
			CapacidadeM3: v.CapacidadeM3, TipoRodado: v.TipoRodado, TipoCarroceria: v.TipoCarroceria, Reboque: v.Reboque})
	}
	return out, nil
}

// lerVeiculo devolve o veículo do id (pgx.ErrNoRows se não existe ou foi excluído).
func lerVeiculo(ctx context.Context, tx pgx.Tx, id uuid.UUID) (VeiculoEntrega, error) {
	vs, err := lerVeiculos(ctx, tx, `AND v.id = $1`, id)
	if err != nil {
		return VeiculoEntrega{}, err
	}
	if len(vs) == 0 {
		return VeiculoEntrega{}, pgx.ErrNoRows
	}
	return vs[0], nil
}

func normalizarPlaca(s string) string {
	s = strings.ToUpper(strings.TrimSpace(s))
	return strings.NewReplacer("-", "", " ", "").Replace(s)
}

func (s *Service) ListarVeiculos(ctx context.Context) (ListaVeiculosEntrega, error) {
	if err := perms.Require(ctx, "vendas.entregas.ver"); err != nil {
		return ListaVeiculosEntrega{}, err
	}
	out := ListaVeiculosEntrega{Items: []VeiculoEntrega{}}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		items, err := lerVeiculos(ctx, tx, `ORDER BY v.ativo DESC, v.placa`)
		if err != nil {
			return err
		}
		out.Items = items
		return nil
	})
	return out, err
}

func validarVeiculo(ctx context.Context, tx pgx.Tx, in *VeiculoEntregaInput) (placa string, err error) {
	f := apperr.Fields{}
	in.UF = strings.ToUpper(strings.TrimSpace(in.UF))
	if in.UF != "" && !br.UFValida(in.UF) {
		f.Add("uf", "Estado inválido.")
	}
	in.RNTRC, in.RENAVAM = br.Digits(in.RNTRC), br.Digits(in.RENAVAM)
	if in.RNTRC != "" && len(in.RNTRC) != 8 {
		f.Add("rntrc", "O RNTRC tem 8 números.")
	}
	if in.RENAVAM != "" && (len(in.RENAVAM) < 9 || len(in.RENAVAM) > 11) {
		f.Add("renavam", "O RENAVAM tem de 9 a 11 números.")
	}
	if in.TipoRodado == "" {
		in.TipoRodado = "05"
	}
	if in.TipoCarroceria == "" {
		in.TipoCarroceria = "02"
	}
	placa = normalizarPlaca(in.Placa)
	if !rePlaca.MatchString(placa) {
		f.Add("placa", "Placa inválida. Use o formato ABC1234 ou ABC1D23.")
	}
	if in.EntregadorID != nil {
		var ativo bool
		e := tx.QueryRow(ctx, `SELECT ativo FROM funcionarios WHERE id = $1 AND deleted_at IS NULL`, *in.EntregadorID).Scan(&ativo)
		if e == pgx.ErrNoRows || (e == nil && !ativo) {
			f.Add("entregador_id", "Entregador não encontrado ou inativo.")
		} else if e != nil {
			return "", e
		}
	}
	return placa, f.Err()
}

func (s *Service) CriarVeiculo(ctx context.Context, in VeiculoEntregaInput) (VeiculoEntrega, error) {
	if err := perms.Require(ctx, "vendas.auxiliares.criar|vendas.entregas.veiculos"); err != nil {
		return VeiculoEntrega{}, err
	}
	var out VeiculoEntrega
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		placa, err := validarVeiculo(ctx, tx, &in)
		if err != nil {
			return err
		}
		ativo := in.Ativo == nil || *in.Ativo
		id := uuid.Must(uuid.NewV7())
		if _, err := tx.Exec(ctx, `INSERT INTO entrega_veiculos (id, tenant_id, placa, descricao, entregador_id, ativo, uf, renavam, rntrc, tara_kg, capacidade_kg, capacidade_m3, tipo_rodado, tipo_carroceria, reboque) VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)`,
			id, placa, strings.TrimSpace(in.Descricao), in.EntregadorID, ativo, in.UF, in.RENAVAM, in.RNTRC, in.TaraKG, in.CapacidadeKG, in.CapacidadeM3, in.TipoRodado, in.TipoCarroceria, in.Reboque); err != nil {
			return db.UnicaEmConflito(err, "Já existe um veículo com esta placa.")
		}
		if err := audit.Log(ctx, tx, "entrega_veiculo", id, "criado", map[string]any{"placa": placa}); err != nil {
			return err
		}
		out, err = lerVeiculo(ctx, tx, id)
		return err
	})
	return out, err
}

func (s *Service) EditarVeiculo(ctx context.Context, id uuid.UUID, in VeiculoEntregaInput) (VeiculoEntrega, error) {
	if err := perms.Require(ctx, "vendas.auxiliares.editar|vendas.entregas.veiculos"); err != nil {
		return VeiculoEntrega{}, err
	}
	var out VeiculoEntrega
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		placa, err := validarVeiculo(ctx, tx, &in)
		if err != nil {
			return err
		}
		ativo := in.Ativo == nil || *in.Ativo
		tag, err := tx.Exec(ctx, `UPDATE entrega_veiculos SET placa = $2, descricao = $3, entregador_id = $4, ativo = $5, uf = $6, renavam = $7, rntrc = $8, tara_kg = $9, capacidade_kg = $10, capacidade_m3 = $11, tipo_rodado = $12, tipo_carroceria = $13, reboque = $14, updated_at = now() WHERE id = $1 AND deleted_at IS NULL`,
			id, placa, strings.TrimSpace(in.Descricao), in.EntregadorID, ativo, in.UF, in.RENAVAM, in.RNTRC, in.TaraKG, in.CapacidadeKG, in.CapacidadeM3, in.TipoRodado, in.TipoCarroceria, in.Reboque)
		if err != nil {
			return db.UnicaEmConflito(err, "Já existe um veículo com esta placa.")
		}
		if tag.RowsAffected() == 0 {
			return apperr.NotFound("Veículo")
		}
		if err := audit.Log(ctx, tx, "entrega_veiculo", id, "editado", map[string]any{"placa": placa}); err != nil {
			return err
		}
		out, err = lerVeiculo(ctx, tx, id)
		return err
	})
	return out, err
}

// RemoverVeiculo apaga o cadastro (as cargas antigas continuam com a placa que tinham).
func (s *Service) RemoverVeiculo(ctx context.Context, id uuid.UUID) error {
	if err := perms.Require(ctx, "vendas.auxiliares.excluir|vendas.entregas.veiculos"); err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE entrega_veiculos SET deleted_at = now(), updated_at = now() WHERE id = $1 AND deleted_at IS NULL`, id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return apperr.NotFound("Veículo")
		}
		return audit.Log(ctx, tx, "entrega_veiculo", id, "removido", nil)
	})
}
