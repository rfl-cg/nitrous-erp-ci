package numeracao

import (
	"context"
	"nitrous/api/internal/platform/edicao"
	"time"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/perms"
)

type Service struct{ db *db.DB }

func NewService(d *db.DB) *Service { return &Service{db: d} }

// NumeracaoRegistro é uma linha da tela de numerações: o último número usado e o próximo que vai sair.
type NumeracaoRegistro struct {
	Tipo      string `json:"tipo" enum:"cliente,fornecedor,transportadora,funcionario,orcamento,venda,cotacao,compra,ajuste,transferencia,lancamento"`
	Grupo     string `json:"grupo"`
	Nome      string `json:"nome"`
	Descricao string `json:"descricao"`
	Ultimo    int64  `json:"ultimo" doc:"Último número usado; documentos valem para a loja atual no modo por loja"`
	Proximo   int64  `json:"proximo"`
	Escopo    string `json:"escopo" enum:"empresa,loja,compartilhado" doc:"empresa: cadastros; loja: só a loja atual; compartilhado: aplica-se a várias lojas (modo único ou por CNPJ)"`
	Editavel  bool   `json:"editavel" doc:"Se o usuário pode ajustar o número (permissão de editar as opções auxiliares do módulo)"`
}

type NumeracaoGeral struct {
	AtualizadoEm   time.Time           `json:"atualizado_em"`
	Modo           string              `json:"modo" enum:"loja,unico,cnpj"`
	ModoTravado    bool                `json:"modo_travado" doc:"Verdadeiro depois do primeiro número de documento reservado: o modo não pode mais ser alterado"`
	ModoMotivo     string              `json:"modo_motivo,omitempty"`
	PodeTrocarModo bool                `json:"pode_trocar_modo" doc:"O usuário tem permissão e o modo ainda não está bloqueado"`
	Registros      []NumeracaoRegistro `json:"registros"`
}

type NumeracaoUltimo struct {
	Tipo   string `json:"tipo" enum:"cliente,fornecedor,transportadora,funcionario,orcamento,venda,cotacao,compra,ajuste,transferencia,lancamento"`
	Ultimo int64  `json:"ultimo" minimum:"0"`
}

type NumeracaoGeralEntrada struct {
	edicao.Precondicao
	Ultimos []NumeracaoUltimo `json:"ultimos" minItems:"1" maxItems:"20"`
}

type NumeracaoModoEntrada struct {
	edicao.Precondicao
	Modo string `json:"modo" enum:"loja,unico,cnpj"`
}

const permModo = "config.numeracoes"
const permVerAlgum = "cadastros.auxiliares.ver|vendas.auxiliares.ver|estoque.auxiliares.ver|financeiro.auxiliares.ver"

func (s *Service) Obter(ctx context.Context) (NumeracaoGeral, error) {
	if err := perms.Require(ctx, permVerAlgum); err != nil {
		return NumeracaoGeral{}, err
	}
	var g NumeracaoGeral
	err := s.db.LeituraConsistente(ctx, func(tx pgx.Tx) error {
		var err error
		g, err = montar(ctx, tx)
		return err
	})
	return g, err
}

func tiposVisiveis(ctx context.Context) []Tipo {
	var tipos []Tipo
	for _, r := range Registros {
		if perms.Has(ctx, r.PermVer) {
			tipos = append(tipos, r.Tipo)
		}
	}
	return tipos
}

func montar(ctx context.Context, tx pgx.Tx) (NumeracaoGeral, error) {
	p := authctx.Atual(ctx)
	var versao time.Time
	if err := VersaoEdicao(ctx, tx, p.LojaID, tiposVisiveis(ctx), &versao); err != nil {
		return NumeracaoGeral{}, err
	}
	est, err := Situacao(ctx, tx)
	if err != nil {
		return NumeracaoGeral{}, err
	}
	g := NumeracaoGeral{AtualizadoEm: versao, Modo: est.Modo, ModoTravado: est.Travado, ModoMotivo: est.Motivo,
		PodeTrocarModo: !est.Travado && perms.Has(ctx, permModo), Registros: []NumeracaoRegistro{}}
	for _, r := range Registros {
		if !perms.Has(ctx, r.PermVer) {
			continue
		}
		u, err := Ultimo(ctx, tx, r.Tipo, p.LojaID)
		if err != nil {
			return g, err
		}
		escopo := "empresa"
		if !r.Cadastro {
			escopo = "loja"
			if est.Modo != ModoLoja {
				escopo = "compartilhado"
			}
		}
		g.Registros = append(g.Registros, NumeracaoRegistro{Tipo: string(r.Tipo), Grupo: r.Grupo, Nome: r.Nome, Descricao: r.Descricao,
			Ultimo: u, Proximo: u + 1, Escopo: escopo, Editavel: perms.Has(ctx, r.PermEdita)})
	}
	return g, nil
}

// Salvar ajusta o último número dos tipos enviados. Cada tipo pede a permissão de editar do seu módulo; tudo ou nada.
func (s *Service) Salvar(ctx context.Context, in NumeracaoGeralEntrada) (NumeracaoGeral, error) {
	if err := perms.Require(ctx, permVerAlgum); err != nil {
		return NumeracaoGeral{}, err
	}
	p := authctx.Atual(ctx)
	vistos := map[Tipo]int64{}
	tipos := []Tipo{}
	f := apperr.Fields{}
	for _, u := range in.Ultimos {
		t := Tipo(u.Tipo)
		r, ok := registro(t)
		if !ok {
			f.Add(u.Tipo, "Registro desconhecido.")
			continue
		}
		if err := perms.Require(ctx, r.PermEdita); err != nil {
			return NumeracaoGeral{}, err
		}
		if _, dup := vistos[t]; !dup {
			tipos = append(tipos, t)
		}
		vistos[t] = u.Ultimo
	}
	if err := f.Err(); err != nil {
		return NumeracaoGeral{}, err
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var versao time.Time
		if err := ConferirEdicao(ctx, tx, p.LojaID, tiposVisiveis(ctx), tipos, in.Versao, &versao); err != nil {
			return err
		}
		for _, t := range Ordenados(tipos) {
			msg, err := Definir(ctx, tx, t, p.LojaID, vistos[t])
			if err != nil {
				return err
			}
			if msg != "" {
				f.Add(string(t), msg)
			}
		}
		return f.Err()
	})
	if err != nil {
		return NumeracaoGeral{}, err
	}
	return s.Obter(ctx)
}

// DefinirModo troca o modo de compartilhamento, só enquanto nenhum documento reservou número.
func (s *Service) DefinirModo(ctx context.Context, in NumeracaoModoEntrada) (NumeracaoGeral, error) {
	if err := perms.Require(ctx, permModo); err != nil {
		return NumeracaoGeral{}, err
	}
	p := authctx.Atual(ctx)
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var versao time.Time
		if err := ConferirEdicao(ctx, tx, p.LojaID, tiposVisiveis(ctx), nil, in.Versao, &versao); err != nil {
			return err
		}
		return DefinirModo(ctx, tx, in.Modo)
	})
	if err != nil {
		return NumeracaoGeral{}, err
	}
	return s.Obter(ctx)
}
