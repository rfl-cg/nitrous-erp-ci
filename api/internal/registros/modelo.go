package registros

import (
	"time"

	"github.com/google/uuid"
)

// RegistroCentral é o formato único de um registro, com os nomes de platform/registro que existem em cada fonte. Nunca traz o
// valor de antes e de depois, nome de cliente final, texto livre nem IP.
type RegistroCentral struct {
	ID          uuid.UUID  `json:"id"`
	Fonte       string     `json:"fonte" enum:"alteracoes,acessos,integracoes,banco,notas,console,eventos,entregas"`
	Quando      time.Time  `json:"quando"`
	Gravidade   string     `json:"gravidade" enum:"erro,aviso,info"`
	Tipo        string     `json:"tipo" enum:"alteracoes,acessos,integracoes,console,tarefas"`
	Area        string     `json:"area"`
	AreaNome    string     `json:"area_nome"`
	Acao        string     `json:"acao" doc:"Código estável da ação"`
	Rotulo      string     `json:"rotulo" doc:"Nome da ação em português"`
	Resultado   string     `json:"resultado" doc:"ok, recusado, erro ou vazio (ainda sem resultado)"`
	CodigoErro  string     `json:"codigo_erro,omitempty"`
	Empresa     *uuid.UUID `json:"empresa,omitempty"`
	EmpresaNome string     `json:"empresa_nome,omitempty" doc:"Só no console"`
	Loja        *uuid.UUID `json:"loja,omitempty"`
	Usuario     string     `json:"usuario,omitempty" doc:"Na empresa, o nome da pessoa; no console, um rótulo curto e estável («Usuário a1b2»)"`
	Agente      string     `json:"agente,omitempty" doc:"Quando quem agiu não foi uma pessoa: chave de API, aplicativo, contador, sistema"`
	Canal       string     `json:"canal,omitempty"`
	ObjetoTipo  string     `json:"objeto_tipo,omitempty"`
	Objeto      *uuid.UUID `json:"objeto,omitempty"`
	Operacao    string     `json:"operacao,omitempty" doc:"Código da operação"`
}

// FonteRegistros diz se uma fonte respondeu. «tecnicos» responde sempre indisponível: os registros técnicos não são armazenados.
type FonteRegistros struct {
	Fonte      string `json:"fonte" enum:"alteracoes,acessos,integracoes,banco,notas,console,eventos,entregas,tecnicos"`
	Nome       string `json:"nome" doc:"Nome da fonte em português"`
	Disponivel bool   `json:"disponivel"`
	Motivo     string `json:"motivo,omitempty"`
}

// PaginaRegistros é uma página da central, do mais recente para o mais antigo.
type PaginaRegistros struct {
	Items      []RegistroCentral `json:"items"`
	Total      int               `json:"total" doc:"Contado até 5001"`
	TotalExato bool              `json:"total_exato"`
	Page       int               `json:"page"`
	PerPage    int               `json:"per_page"`
	De         time.Time         `json:"de" doc:"Início do período consultado"`
	Ate        time.Time         `json:"ate" doc:"Fim do período consultado (exclusivo)"`
	Proximo    string            `json:"proximo,omitempty" doc:"Cursor da continuação: envie em «cursor» com os mesmos filtros, «de» e «ate»"`
	Fontes     []FonteRegistros  `json:"fontes"`
	// o filtro de área não depende do resumo: se os números falharem, a lista ainda traz as áreas
	AreasFiltro []OpcaoAreaRegistros `json:"areas_filtro" doc:"Todas as áreas, em ordem de nome"`
}

// PontoRegistros é a contagem de um intervalo (uma hora ou um dia de Brasília).
type PontoRegistros struct {
	Inicio time.Time `json:"inicio"`
	Info   int       `json:"info"`
	Aviso  int       `json:"aviso"`
	Erro   int       `json:"erro"`
}

// AreaRegistros é o total de erros de uma área.
type AreaRegistros struct {
	Area  string `json:"area"`
	Nome  string `json:"nome"`
	Total int    `json:"total"`
}

// OpcaoAreaRegistros é uma área que a consulta aceita no filtro «area».
type OpcaoAreaRegistros struct {
	Area string `json:"area"`
	Nome string `json:"nome"`
}

// ResumoRegistros são os números do período: por intervalo e erros por área.
type ResumoRegistros struct {
	De           time.Time            `json:"de"`
	Ate          time.Time            `json:"ate"`
	Intervalo    string               `json:"intervalo" enum:"hora,dia"`
	Total        int                  `json:"total"`
	Erros        int                  `json:"erros"`
	Avisos       int                  `json:"avisos"`
	Areas        int                  `json:"areas" doc:"Áreas com algum registro"`
	AreasFiltro  []OpcaoAreaRegistros `json:"areas_filtro" doc:"Todas as áreas, em ordem de nome"`
	Pontos       []PontoRegistros     `json:"pontos"`
	ErrosPorArea []AreaRegistros      `json:"erros_por_area"`
	Fontes       []FonteRegistros     `json:"fontes"`
}

// PassoOperacao é um passo do caminho de uma operação. Só o deslocamento no tempo: a duração de cada etapa não é guardada.
type PassoOperacao struct {
	RegistroCentral
	DeslocamentoMS int64  `json:"deslocamento_ms" doc:"Milissegundos desde o primeiro passo"`
	OperacaoOrigem string `json:"operacao_origem,omitempty" doc:"Código da operação que provocou este passo"`
}

// CaminhoOperacao são os passos de uma operação, do primeiro para o último.
type CaminhoOperacao struct {
	Operacao string           `json:"operacao"`
	Passos   []PassoOperacao  `json:"passos"`
	Cortado  bool             `json:"cortado" doc:"Há mais de 200 passos"`
	Fontes   []FonteRegistros `json:"fontes"`
}
