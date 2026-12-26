// Package agenda é a Agenda unificada (AG-01 a AG-06, fase F1): os itens próprios da pessoa (compromisso, tarefa, lembrete e retorno,
// gravados em agenda_itens) mais as camadas do sistema, que são só projeções de leitura das tabelas de cada módulo (provedores:
// vendas, financeiro, aniversários, entregas, visitas e estoque). Nada do sistema é copiado para a agenda; clicar abre o registro de
// origem. O handler HTTP e o MCP chamam o mesmo Service. Plano e decisões: docs/modulos/agenda.md e PENDENCIAS.md (item 17).
package agenda

import (
	"time"

	"github.com/google/uuid"
)

// Permissões da Agenda.
const (
	PermVer       = "agenda.ver"        // usa a própria agenda e vê as camadas que o grupo permite
	PermEditar    = "agenda.editar"     // cria, edita, conclui e exclui os próprios itens
	PermEquipeVer = "agenda.equipe.ver" // vê a agenda das outras pessoas (item privado aparece como «Ocupado»)
	PermAtribuir  = "agenda.atribuir"   // atribui tarefa e convida pessoas da empresa para um compromisso
)

// Camadas (chave estável usada pela API, pelas preferências e pela tela).
const (
	CamadaMeus         = "meus"
	CamadaVendas       = "vendas"
	CamadaFinanceiro   = "financeiro"
	CamadaAniversarios = "aniversarios"
	CamadaEntregas     = "entregas"
	CamadaVisitas      = "visitas"
	CamadaEstoque      = "estoque"
	CamadaRetomadas    = "retomadas"
	CamadaCompras      = "compras"
	CamadaCheques      = "cheques"
	CamadaFiscal       = "fiscal"
	CamadaMarketing    = "marketing"
	CamadaObrigacoes   = "obrigacoes"
	CamadaCadencias    = "cadencias"
	CamadaGoogle       = "google"
	CamadaOutlook      = "outlook" // CRM-G14: o «Ocupado» do Outlook (mesma tabela e mesmo motor do Google)
)

const (
	TipoCompromisso = "compromisso"
	TipoTarefa      = "tarefa"
	TipoLembrete    = "lembrete"
	TipoRetorno     = "retorno"

	EscopoMinhas = "minhas"
	EscopoEquipe = "equipe"

	// Papéis e respostas de quem participa de um item (AG-08).
	PapelDono         = "dono"
	PapelParticipante = "participante"
	PapelAtribuido    = "atribuido"
	RespPendente      = "pendente"
	RespAceito        = "aceito"
	RespRecusado      = "recusado"

	// Escopos de uma mudança num item com repetição.
	EscopoSoEsta        = "so_esta"
	EscopoEstaEProximas = "esta_e_proximas"
	EscopoTodas         = "todas"

	// maxDias é o maior intervalo de uma consulta (o mês tem 42 dias na grade; a lista pede até três meses).
	maxDias = 93
	// maxPorProvedor limita as linhas que um provedor devolve por consulta.
	maxPorProvedor = 3000
)

// AgendaItem é um item da agenda: próprio (camada «meus») ou projeção de um módulo (somente leitura).
type AgendaItem struct {
	ID             string           `json:"id" doc:"Id (uuid) do item próprio; nos itens do sistema, uma chave estável como «pedido:…:validade»"`
	Camada         string           `json:"camada" enum:"meus,vendas,financeiro,aniversarios,entregas,visitas,estoque,retomadas,compras,cheques,fiscal,marketing,obrigacoes,cadencias,google,outlook"`
	Tipo           string           `json:"tipo" doc:"Item próprio: compromisso, tarefa, lembrete ou retorno. Item do sistema: o tipo do fato (orcamento_validade, vencimento_receber…)"`
	Titulo         string           `json:"titulo"`
	Subtitulo      string           `json:"subtitulo"`
	Descricao      string           `json:"descricao"`
	Local          string           `json:"local"`
	Inicio         time.Time        `json:"inicio"`
	Fim            *time.Time       `json:"fim"`
	DiaTodo        bool             `json:"dia_todo"`
	Dia            string           `json:"dia" doc:"Dia (AAAA-MM-DD) de Brasília em que o item cai"`
	Concluido      bool             `json:"concluido"`
	ConcluidoEm    *time.Time       `json:"concluido_em"`
	Resultado      string           `json:"resultado"`
	Atrasado       bool             `json:"atrasado" doc:"Tarefa ou retorno em aberto cujo dia já passou"`
	DonoID         *uuid.UUID       `json:"dono_id"`
	DonoNome       string           `json:"dono_nome"`
	Visibilidade   string           `json:"visibilidade" enum:"privado,equipe"`
	Ocupado        bool             `json:"ocupado" doc:"Item privado de outra pessoa: só o horário é mostrado, sem título nem detalhes"`
	LojaID         *uuid.UUID       `json:"loja_id"`
	PessoaID       *uuid.UUID       `json:"pessoa_id" doc:"Cliente do retorno"`
	PessoaNome     string           `json:"pessoa_nome"`
	OrigemTipo     string           `json:"origem_tipo" enum:"pedido,pessoa,visita,lancamento,compra,item,nota,"`
	OrigemID       *uuid.UUID       `json:"origem_id"`
	SomenteLeitura bool             `json:"somente_leitura" doc:"Item do sistema (ou de outra pessoa): a data muda no registro de origem"`
	Link           string           `json:"link" doc:"Caminho da tela do registro de origem, dentro do app"`
	OrigemLink     string           `json:"origem_link" doc:"Item próprio nascido de um lançamento, compra, item ou nota: caminho da tela do registro (vazio se o registro foi excluído). É o «Ver origem»"`
	Quantidade     int              `json:"quantidade" doc:"Itens agrupados neste (ex.: 4 contas que vencem no dia); 1 quando não agrupa"`
	Total          string           `json:"total" doc:"Soma dos valores agrupados, quando houver"`
	Lembretes      []AgendaLembrete `json:"lembretes"`
	Repetir        string           `json:"repetir" doc:"Regra de repetição da série (subconjunto de RRULE: FREQ, INTERVAL, BYDAY, BYMONTHDAY, BYSETPOS=-1, COUNT ou UNTIL); vazio: item de uma data só"`
	Ocorrencia     string           `json:"ocorrencia" doc:"Item com repetição: o dia (AAAA-MM-DD) da ocorrência que este registro representa; é o valor informado em «ocorrencia» ao alterar, concluir ou excluir. Vazio: item de uma data só"`

	Participantes []AgendaParticipante `json:"participantes" doc:"Quem foi convidado ou recebeu a tarefa (o dono vem primeiro, como «dono»). Vazio: item só do dono. Não incluído no item «Ocupado»"`
	MeuPapel      string               `json:"meu_papel" enum:"participante,atribuido," doc:"Item de outra pessoa em que você participa: seu papel. Vazio nos demais"`
	MinhaResposta string               `json:"minha_resposta" enum:"pendente,aceito,recusado," doc:"Item de outra pessoa em que você participa: a sua resposta (pendente mostra Aceitar e Recusar). Vazio nos demais"`
	PodeConcluir  bool                 `json:"pode_concluir" doc:"Tarefa ou retorno atribuído a você: você pode concluir mesmo sem ser o dono (só o dono altera e exclui)"`
}

// AgendaParticipante é uma pessoa de um item da agenda e a resposta dela.
type AgendaParticipante struct {
	UserID       uuid.UUID  `json:"user_id"`
	Nome         string     `json:"nome"`
	Papel        string     `json:"papel" enum:"dono,participante,atribuido"`
	Resposta     string     `json:"resposta" enum:"pendente,aceito,recusado"`
	RespondidoEm *time.Time `json:"respondido_em"`
}

// AgendaParticipantesInput troca quem participa de um item próprio: a tarefa (ou retorno) tem uma pessoa atribuída; o compromisso, convidados.
type AgendaParticipantesInput struct {
	AtribuirA  *uuid.UUID  `json:"atribuir_a,omitempty" required:"false" doc:"Tarefa ou retorno: a pessoa que recebe a tarefa (vazio: sem atribuição). Exige agenda.atribuir"`
	Convidados []uuid.UUID `json:"convidados,omitempty" required:"false" maxItems:"30" doc:"Compromisso: as pessoas convidadas (a lista substitui a atual; vazia remove todas). Exige agenda.atribuir"`
}

// AgendaRespostaInput é a resposta a um convite ou a uma tarefa atribuída.
type AgendaRespostaInput struct {
	Resposta string `json:"resposta" enum:"aceito,recusado"`
}

// AgendaFaixa é um trecho ocupado do dia.
type AgendaFaixa struct {
	Inicio  time.Time `json:"inicio"`
	Fim     time.Time `json:"fim"`
	DiaTodo bool      `json:"dia_todo"`
}

// AgendaDisponibilidadePessoa é a ocupação de uma pessoa num dia: as faixas ocupadas já juntadas (sem sobreposição).
type AgendaDisponibilidadePessoa struct {
	UserID     uuid.UUID     `json:"user_id"`
	Nome       string        `json:"nome"`
	Faixas     []AgendaFaixa `json:"faixas"`
	OcupadoMin int           `json:"ocupado_min" doc:"Soma, em minutos, das faixas ocupadas dentro do dia"`
}

// AgendaDisponibilidade é a ocupação de um dia para quem vai marcar um compromisso.
type AgendaDisponibilidade struct {
	Dia     string                        `json:"dia"`
	Pessoas []AgendaDisponibilidadePessoa `json:"pessoas"`
}

// AgendaLembrete é um aviso do item: o sino e/ou o e-mail, tantos minutos antes.
type AgendaLembrete struct {
	AntesMin int    `json:"antes_min" minimum:"0" maximum:"20160"`
	Canal    string `json:"canal" enum:"sino,email"`
}

// AgendaCamada é uma camada da agenda e o estado dela para quem pediu.
type AgendaCamada struct {
	Chave      string `json:"chave" enum:"meus,vendas,financeiro,aniversarios,entregas,visitas,estoque,retomadas,compras,cheques,fiscal,marketing,obrigacoes,cadencias,google,outlook"`
	Nome       string `json:"nome"`
	Permissao  string `json:"permissao" doc:"Permissão que libera a camada (alternativas separadas por «|»)"`
	Estado     string `json:"estado" enum:"ok,trancada,desligada,indisponivel" doc:"trancada: o grupo não tem a permissão; desligada: o usuário a desativou;  indisponivel: a consulta falhou (a agenda segue sem ela)"`
	Quantidade int    `json:"quantidade"`
}

// AgendaVisao é a resposta da agenda de um intervalo: itens próprios e das camadas, na ordem do início.
type AgendaVisao struct {
	De      string         `json:"de"`
	Ate     string         `json:"ate"`
	Escopo  string         `json:"escopo" enum:"minhas,equipe"`
	Itens   []AgendaItem   `json:"itens"`
	Camadas []AgendaCamada `json:"camadas"`
}

// AgendaHoje é o resumo para o Painel e o Modo vendedor.
type AgendaHoje struct {
	Data            string         `json:"data"`
	Proximos        []AgendaItem   `json:"proximos" doc:"O que falta no dia: compromissos, lembretes, tarefas e retornos em aberto, e o que as camadas trazem"`
	ItensHoje       int            `json:"itens_hoje"`
	TarefasAbertas  int            `json:"tarefas_abertas"`
	RetornosAbertos int            `json:"retornos_abertos"`
	Atrasados       int            `json:"atrasados" doc:"Tarefas e retornos em aberto de dias anteriores"`
	Camadas         []AgendaCamada `json:"camadas"`
}

// AgendaItemInput é o item próprio a criar.
type AgendaItemInput struct {
	Tipo         string           `json:"tipo" enum:"compromisso,tarefa,lembrete,retorno"`
	Titulo       string           `json:"titulo" minLength:"1" maxLength:"160"`
	Descricao    string           `json:"descricao,omitempty" required:"false" maxLength:"2000"`
	Local        string           `json:"local,omitempty" required:"false" maxLength:"160"`
	Inicio       time.Time        `json:"inicio" doc:"Início (com fuso). Em «dia todo» vale só o dia de Brasília"`
	Fim          *time.Time       `json:"fim,omitempty" required:"false"`
	DiaTodo      bool             `json:"dia_todo,omitempty" required:"false"`
	LojaID       *uuid.UUID       `json:"loja_id,omitempty" required:"false" doc:"Vazio: a agenda da empresa toda"`
	Visibilidade string           `json:"visibilidade,omitempty" required:"false" enum:"privado,equipe,"`
	PessoaID     *uuid.UUID       `json:"pessoa_id,omitempty" required:"false" doc:"Cliente (obrigatório no retorno)"`
	OrigemTipo   string           `json:"origem_tipo,omitempty" required:"false" enum:"pedido,pessoa,visita,lancamento,compra,item,nota,"`
	OrigemID     *uuid.UUID       `json:"origem_id,omitempty" required:"false" doc:"Registro de onde o retorno nasceu (orçamento ou venda, cliente…)"`
	Lembretes    []AgendaLembrete `json:"lembretes,omitempty" required:"false" maxItems:"6" doc:"Omitido: usa o lembrete padrão das preferências. Lista vazia: sem lembrete"`
	AtribuirA    *uuid.UUID       `json:"atribuir_a,omitempty" required:"false" doc:"Tarefa ou retorno: atribui a outra pessoa da empresa (que tenha acesso à loja do item). Exige agenda.atribuir"`
	Convidados   []uuid.UUID      `json:"convidados,omitempty" required:"false" maxItems:"30" doc:"Compromisso: convida pessoas da empresa. Exige agenda.atribuir"`
	Repetir      string           `json:"repetir,omitempty" required:"false" maxLength:"200" doc:"Repetição, ex.: FREQ=WEEKLY;BYDAY=MO,WE (semanal), FREQ=MONTHLY;BYMONTHDAY=5, FREQ=MONTHLY;BYDAY=MO,TU,WE,TH,FR;BYSETPOS=-1 (último dia útil), FREQ=DAILY;INTERVAL=2;COUNT=10, FREQ=YEARLY;UNTIL=20301231. Vazio: não repete"`
}

// AgendaItemAlteracao muda só o que vier preenchido (arrastar para reagendar manda inicio e fim).
type AgendaItemAlteracao struct {
	Titulo       *string           `json:"titulo,omitempty" required:"false" minLength:"1" maxLength:"160"`
	Descricao    *string           `json:"descricao,omitempty" required:"false" maxLength:"2000"`
	Local        *string           `json:"local,omitempty" required:"false" maxLength:"160"`
	Inicio       *time.Time        `json:"inicio,omitempty" required:"false"`
	Fim          *time.Time        `json:"fim,omitempty" required:"false"`
	SemFim       bool              `json:"sem_fim,omitempty" required:"false" doc:"Remove o fim"`
	DiaTodo      *bool             `json:"dia_todo,omitempty" required:"false"`
	LojaID       *uuid.UUID        `json:"loja_id,omitempty" required:"false"`
	Visibilidade *string           `json:"visibilidade,omitempty" required:"false" enum:"privado,equipe"`
	PessoaID     *uuid.UUID        `json:"pessoa_id,omitempty" required:"false"`
	Lembretes    *[]AgendaLembrete `json:"lembretes,omitempty" required:"false" maxItems:"6"`
	Repetir      *string           `json:"repetir,omitempty" required:"false" maxLength:"200" doc:"Muda a repetição (vazio remove). Só vale com escopo «todas» ou «esta_e_proximas»"`
	Escopo       string            `json:"escopo,omitempty" required:"false" enum:"so_esta,esta_e_proximas,todas," doc:"Item com repetição: o alcance da alteração (padrão: todas). «so_esta» aceita só titulo, inicio e fim; «esta_e_proximas» divide a série na ocorrência"`
	Ocorrencia   string            `json:"ocorrencia,omitempty" required:"false" doc:"Item com repetição: o dia (AAAA-MM-DD) da ocorrência que se está alterando (obrigatório em so_esta e esta_e_proximas; em «todas», o início informado é o desta ocorrência e a série acompanha a alteração)"`
}

// AgendaConcluirInput conclui uma tarefa ou um retorno.
type AgendaConcluirInput struct {
	Resultado  string `json:"resultado,omitempty" required:"false" maxLength:"500" doc:"Como terminou o retorno (ligou, não atendeu, pediu orçamento…)"`
	Ocorrencia string `json:"ocorrencia,omitempty" required:"false" doc:"Item com repetição: o dia (AAAA-MM-DD) da ocorrência concluída (obrigatório; a série não conclui)"`
}

// AgendaSonecaInput adia o aviso do item.
type AgendaSonecaInput struct {
	Minutos int `json:"minutos" minimum:"1" maximum:"1440"`
}

// AgendaPreferencias são as escolhas da pessoa.
type AgendaPreferencias struct {
	CamadasOcultas      []string `json:"camadas_ocultas" maxItems:"500" doc:"Camadas que o usuário desativou (padrão: nenhuma)"`
	VisaoPadrao         string   `json:"visao_padrao" enum:"dia,semana,mes,lista"`
	LembreteMin         *int     `json:"lembrete_min" doc:"Antecedência padrão do aviso no sino, em minutos; vazio: sem lembrete"`
	LembreteEmail       bool     `json:"lembrete_email" doc:"Enviar também o lembrete por e-mail"`
	ResumoEmail         bool     `json:"resumo_email" required:"false" doc:"Receber «Sua agenda de hoje» por e-mail, uma vez por dia, só para a própria pessoa (desativado por padrão)"`
	ResumoHora          *int     `json:"resumo_hora" required:"false" minimum:"0" maximum:"23" doc:"Hora cheia (0 a 23, horário de Brasília) em que o resumo é enviado;  omitido: mantém a atual (padrão 8)"`
	LembreteWhatsApp    *bool    `json:"lembrete_whatsapp,omitempty" required:"false" doc:"Enviar o lembrete do sino também ao WhatsApp do próprio celular confirmado (desativado por padrão); omitido: mantém"`
	WhatsAppImpedimento string   `json:"whatsapp_impedimento,omitempty" required:"false" readOnly:"true" enum:"sem_canal,sem_celular,saiu,sino_desligado,fora_da_janela" doc:"Motivo pelo qual o lembrete não seria entregue no WhatsApp agora (ausente: seria entregue); só leitura"`
}

// AgendaPessoa é alguém cuja agenda dá para ver (escopo «Equipe»).
type AgendaPessoa struct {
	ID   uuid.UUID `json:"id"`
	Nome string    `json:"nome"`
}

// AgendaFiltro é o pedido da visão mesclada.
type AgendaFiltro struct {
	De      string
	Ate     string
	Escopo  string
	Pessoas []uuid.UUID
	LojaID  string // id, «todas» ou vazio (= todas as lojas a que a pessoa tem acesso)
	Camadas []string
	Tipos   []string
	Abertos bool // só tarefas e retornos ainda em aberto

	// OrigemTipo e OrigemID (AG-14, «Tarefas desta conta»): só os itens ligados a este registro, de qualquer data, abertos e feitos.
	OrigemTipo string
	OrigemID   uuid.UUID
}

// AgendaPorOrigem são os itens ligados a um registro (AG-14, «Tarefas desta conta»).
type AgendaPorOrigem struct {
	Itens []AgendaItem `json:"itens"`
}
