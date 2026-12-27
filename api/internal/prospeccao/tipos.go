package prospeccao

import (
	"time"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/httpapi"
)

const (
	PermVer    = "prospeccao.ver"
	PermEditar = "prospeccao.editar"
)

type Prospeccao struct {
	ID           uuid.UUID      `json:"id"`
	LojaID       uuid.UUID      `json:"loja_id"`
	Loja         string         `json:"loja"`
	Nome         string         `json:"nome"`
	Telefone     string         `json:"telefone" sensivel:"contato"`
	Porte        string         `json:"porte"`
	Ramo         string         `json:"ramo"`
	CNPJ         string         `json:"cnpj"`
	Endereco     string         `json:"endereco" sensivel:"contato"`
	Bairro       string         `json:"bairro"`
	Lat          float64        `json:"lat"`
	Lng          float64        `json:"lng"`
	VendedorID   *uuid.UUID     `json:"vendedor_id"`
	Vendedor     string         `json:"vendedor"`
	ClienteID    *uuid.UUID     `json:"cliente_id"`
	RotaID       *uuid.UUID     `json:"rota_id"`
	SemInteresse bool           `json:"sem_interesse"`
	VisitadoEm   *time.Time     `json:"visitado_em"`
	CriadoEm     time.Time      `json:"criado_em"`
	CamposExtras map[string]any `json:"campos_extras" doc:"Campos personalizados (id do campo → valor); definições em /campos-extras (entidade prospeccao)"`
	// CRM-G10: de onde a ficha veio e o que o lead trouxe. Lead não tem foto nem ponto no mapa (lat e lng 0).
	Origem          string     `json:"origem" enum:"campo,formulario,whatsapp,planilha,api"`
	Email           string     `json:"email" sensivel:"contato"`
	Cidade          string     `json:"cidade"`
	UF              string     `json:"uf"`
	Mensagem        string     `json:"mensagem"`
	ConsentimentoEm *time.Time `json:"consentimento_em"`
}

type ProspeccaoInput struct {
	ID                   uuid.UUID      `json:"id"`
	Nome                 string         `json:"nome" minLength:"1" maxLength:"160"`
	Telefone             string         `json:"telefone,omitempty" maxLength:"40"`
	Porte                string         `json:"porte" enum:"P,M,G"`
	Ramo                 string         `json:"ramo,omitempty" maxLength:"80"`
	CNPJ                 string         `json:"cnpj,omitempty" maxLength:"18" doc:"CNPJ lido da foto da fachada (descartado se inválido)"`
	Endereco             string         `json:"endereco,omitempty" maxLength:"200"`
	Bairro               string         `json:"bairro,omitempty" maxLength:"100"`
	Lat                  float64        `json:"lat" minimum:"-90" maximum:"90"`
	Lng                  float64        `json:"lng" minimum:"-180" maximum:"180"`
	Foto                 string         `json:"foto" maxLength:"550000"`
	ConfirmarDuplicidade bool           `json:"confirmar_duplicidade,omitempty"`
	CamposExtras         map[string]any `json:"campos_extras,omitempty" required:"false" doc:"Campos personalizados da empresa (id do campo → valor). Em campo numérico, número JSON vale o que é; texto é lido em pt-BR: «1.000» é mil e «1,5» um e meio"`
}

type FiltroProspeccao struct {
	httpapi.ListParams
	Bairro        string   `query:"bairro"`
	SemTelefone   bool     `query:"sem_telefone"`
	NuncaVisitado bool     `query:"nunca_visitado"`
	SemDono       bool     `query:"sem_dono"`
	Minhas        bool     `query:"minhas"`
	Arquivadas    bool     `query:"arquivadas"`
	Campo         []string `query:"campo,explode" maxItems:"20" doc:"Filtro por campo personalizado filtrável: id_do_campo:valor (repita para vários)"`
	Origem        string   `query:"origem" enum:"campo,formulario,whatsapp,planilha,api" doc:"Apenas as fichas dessa origem (CRM-G10)"`
}

type ProspeccaoEvento struct {
	Tipo   string    `json:"tipo"`
	Recado string    `json:"recado"`
	Em     time.Time `json:"em"`
}

type ProspeccaoDetalhe struct {
	Prospeccao
	Historico []ProspeccaoEvento `json:"historico"`
}

type EncaminharProspeccao struct {
	VendedorID uuid.UUID `json:"vendedor_id"`
	PorNaRota  *bool     `json:"por_na_rota,omitempty"`
	Recado     string    `json:"recado,omitempty" maxLength:"500"`
}

type VendedorProspeccao struct {
	ID   uuid.UUID `json:"id"`
	Nome string    `json:"nome"`
}
