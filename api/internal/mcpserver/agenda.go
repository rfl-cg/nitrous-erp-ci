package mcpserver

import (
	"context"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/num"
	"time"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/agenda"
	"nitrous/api/internal/conversa"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
)

// AG-02/AG-06: a Agenda. As ferramentas chamam o mesmo service da API; as camadas do sistema só voltam se o token tem a permissão de cada
// uma, e a agenda de outra pessoa exige agenda.equipe.ver.

type ListarAgendaIn struct {
	De      string `json:"de,omitempty" jsonschema:"AAAA-MM-DD (padrão: hoje)"`
	Ate     string `json:"ate,omitempty" jsonschema:"AAAA-MM-DD, inclusive (padrão: 6 dias depois de «de»; no máximo 93 dias)"`
	Escopo  string `json:"escopo,omitempty" jsonschema:"minhas (padrão) ou equipe (exige agenda.equipe.ver)"`
	Camadas string `json:"camadas,omitempty" jsonschema:"chaves separadas por vírgula: meus, vendas, financeiro, aniversarios, entregas, visitas, estoque, retomadas, compras, cheques, fiscal, marketing, obrigacoes, cadencias, google e outlook (blocos «ocupado» da agenda Google ou Outlook, apenas de quem conectou) (padrão: todas as que o token pode ver)"`
	Tipos   string `json:"tipos,omitempty" jsonschema:"itens próprios: compromisso, tarefa, lembrete, retorno (vírgula)"`
	Abertos bool   `json:"abertos,omitempty" jsonschema:"apenas tarefas e retornos em aberto"`
	LojaID  string `json:"loja_id,omitempty" jsonschema:"id (uuid) da loja (padrão: todas as lojas a que o token tem acesso)"`
}

type CriarCompromissoIn struct {
	Titulo      string `json:"titulo" jsonschema:"nome do compromisso, ex.: Reunião com fornecedor"`
	Inicio      string `json:"inicio" jsonschema:"data e hora com fuso, ex.: 2026-12-03T14:00:00-03:00. Em dia_todo, apenas o dia é considerado"`
	Fim         string `json:"fim,omitempty" jsonschema:"data e hora com fuso"`
	DiaTodo     bool   `json:"dia_todo,omitempty" jsonschema:"true para evento de dia inteiro, sem horário"`
	Local       string `json:"local,omitempty" jsonschema:"onde acontece, opcional"`
	Descricao   string `json:"descricao,omitempty" jsonschema:"detalhes, opcional"`
	Privado     bool   `json:"privado,omitempty" jsonschema:"a equipe vê apenas «Ocupado»"`
	LembreteMin *int   `json:"lembrete_min,omitempty" minimum:"0" maximum:"20160" jsonschema:"avisar no sino tantos minutos antes (omitido: o padrão das preferências; 0 = no horário marcado)"`
	Repetir     string `json:"repetir,omitempty" jsonschema:"repetição (opcional), ex.: FREQ=WEEKLY;BYDAY=MO,WE | FREQ=MONTHLY;BYMONTHDAY=5 | FREQ=MONTHLY;BYDAY=MO,TU,WE,TH,FR;BYSETPOS=-1 (último dia útil) | FREQ=DAILY;INTERVAL=2;COUNT=10 | FREQ=YEARLY;UNTIL=20301231. listar_agenda devolve cada ocorrência com o campo ocorrencia"`
}

type CriarTarefaIn struct {
	Titulo     string `json:"titulo" jsonschema:"texto curto da tarefa"`
	Prazo      string `json:"prazo" jsonschema:"AAAA-MM-DD (a tarefa vale o dia todo) ou data e hora com fuso"`
	Descricao  string `json:"descricao,omitempty" jsonschema:"detalhes, opcional"`
	Privado    bool   `json:"privado,omitempty" jsonschema:"true: apenas você vê"`
	Repetir    string `json:"repetir,omitempty" jsonschema:"repetição (opcional), ex.: FREQ=WEEKLY;BYDAY=MO,WE | FREQ=MONTHLY;BYMONTHDAY=5 | FREQ=MONTHLY;BYDAY=MO,TU,WE,TH,FR;BYSETPOS=-1 (último dia útil) | FREQ=DAILY;INTERVAL=2;COUNT=10 | FREQ=YEARLY;UNTIL=20301231. listar_agenda devolve cada ocorrência com o campo ocorrencia"`
	AtribuirA  string `json:"atribuir_a,omitempty" jsonschema:"id (uuid) de uma pessoa da empresa que recebe a tarefa (exige agenda.atribuir); ela aceita ou recusa e pode concluir"`
	OrigemTipo string `json:"origem_tipo,omitempty" jsonschema:"lancamento, compra, item ou nota: o registro vinculado à tarefa (com origem_id); a tarefa leva de volta a ele com «Ver origem»"`
	OrigemID   string `json:"origem_id,omitempty" jsonschema:"id (uuid) do lançamento, da compra, do item ou da nota de origem (da empresa e de uma loja a que você tem acesso)"`
}

type ResponderConviteAgendaIn struct {
	ID       string `json:"id" jsonschema:"id (uuid) da tarefa atribuída ou do compromisso a que você foi convidado"`
	Resposta string `json:"resposta" jsonschema:"aceito ou recusado"`
}

type DisponibilidadeAgendaIn struct {
	Dia     string `json:"dia" jsonschema:"AAAA-MM-DD"`
	Pessoas string `json:"pessoas,omitempty" jsonschema:"ids de usuário separados por vírgula (padrão: você; ver outras pessoas exige agenda.equipe.ver)"`
}

type CriarLembreteIn struct {
	Titulo    string `json:"titulo" jsonschema:"texto curto do lembrete"`
	Quando    string `json:"quando" jsonschema:"data e hora com fuso, ex.: 2026-12-03T09:00:00-03:00 (ou AAAA-MM-DD para o dia todo)"`
	Descricao string `json:"descricao,omitempty" jsonschema:"detalhes, opcional"`
	Privado   bool   `json:"privado,omitempty" jsonschema:"true: apenas você vê"`
}

type AgendarRetornoIn struct {
	ClienteID  string `json:"cliente_id" jsonschema:"id (uuid) do cliente"`
	Quando     string `json:"quando" jsonschema:"AAAA-MM-DD (o dia todo) ou data e hora com fuso"`
	Titulo     string `json:"titulo,omitempty" jsonschema:"padrão: «Retornar para o cliente»"`
	Descricao  string `json:"descricao,omitempty" jsonschema:"o que tratar no retorno, opcional"`
	OrigemTipo string `json:"origem_tipo,omitempty" jsonschema:"pedido ou pessoa: o registro de onde nasceu o retorno"`
	OrigemID   string `json:"origem_id,omitempty" jsonschema:"id (uuid) do orçamento, da venda ou do cliente de origem"`
}

type ConcluirItemAgendaIn struct {
	ID         string `json:"id" jsonschema:"id (uuid) da tarefa ou do retorno"`
	Resultado  string `json:"resultado,omitempty" jsonschema:"como terminou (ligou, não atendeu, pediu orçamento…)"`
	Ocorrencia string `json:"ocorrencia,omitempty" jsonschema:"tarefa com repetição: o dia (AAAA-MM-DD) da ocorrência concluída, como veio em listar_agenda (obrigatório nela)"`
}

type VerItemAgendaIn struct {
	ID string `json:"id" jsonschema:"id (uuid) do item da agenda (veja listar_agenda)"`
}

type AgendaPorOrigemIn struct {
	OrigemTipo string `json:"origem_tipo" jsonschema:"lancamento, compra, item ou nota: o tipo do registro"`
	OrigemID   string `json:"origem_id" jsonschema:"id (uuid) do lançamento, da compra, do item ou da nota"`
}

// AgendaPessoasOut envolve a lista de pessoas (a resposta de uma ferramenta é sempre um objeto).
type AgendaPessoasOut struct {
	Pessoas []agenda.AgendaPessoa `json:"pessoas" jsonschema:"quem tem agenda para escolher no escopo equipe, atribuir ou convidar"`
}

type AlterarItemAgendaIn struct {
	ID           string  `json:"id" jsonschema:"id (uuid) do item próprio a alterar"`
	Titulo       *string `json:"titulo,omitempty" jsonschema:"novo título (omitido: mantém)"`
	Descricao    *string `json:"descricao,omitempty" jsonschema:"nova descrição; vazio remove (omitido: mantém)"`
	Local        *string `json:"local,omitempty" jsonschema:"novo local; vazio remove (omitido: mantém)"`
	Inicio       string  `json:"inicio,omitempty" jsonschema:"novo início: AAAA-MM-DD (dia todo, a menos que dia_todo=false) ou data e hora com fuso. Para reagendar, envie inicio e fim"`
	Fim          string  `json:"fim,omitempty" jsonschema:"novo fim, data e hora com fuso"`
	SemFim       bool    `json:"sem_fim,omitempty" jsonschema:"true remove o fim"`
	DiaTodo      *bool   `json:"dia_todo,omitempty" jsonschema:"true torna o item um evento de dia inteiro; false volta a ter horário definido (omitido: mantém)"`
	LojaID       string  `json:"loja_id,omitempty" jsonschema:"id (uuid) da loja do item (quem participa precisa ter acesso a ela)"`
	Visibilidade string  `json:"visibilidade,omitempty" jsonschema:"privado (a equipe vê apenas «Ocupado») ou equipe"`
	ClienteID    string  `json:"cliente_id,omitempty" jsonschema:"id (uuid) do cliente ao qual o item é vinculado"`
	LembreteMin  *int    `json:"lembrete_min,omitempty" minimum:"0" maximum:"20160" jsonschema:"substitui os lembretes por um aviso no sino tantos minutos antes (0 = no horário marcado); omitido: mantém"`
	SemLembrete  bool    `json:"sem_lembrete,omitempty" jsonschema:"true remove todos os lembretes do item"`
	Repetir      *string `json:"repetir,omitempty" jsonschema:"nova repetição (mesma regra de criar_compromisso); vazio remove. Aplica-se apenas com escopo todas ou esta_e_proximas; em esta_e_proximas, COUNT igual ao da série antiga considera as ocorrências restantes"`
	Escopo       string  `json:"escopo,omitempty" jsonschema:"item com repetição: so_esta, esta_e_proximas ou todas (padrão: todas). so_esta aceita apenas titulo, inicio e fim"`
	Ocorrencia   string  `json:"ocorrencia,omitempty" jsonschema:"item com repetição: o dia (AAAA-MM-DD) da ocorrência a alterar, conforme retornado em listar_agenda (obrigatório em so_esta e esta_e_proximas)"`
}

type ReabrirItemAgendaIn struct {
	ID         string `json:"id" jsonschema:"id (uuid) da tarefa ou do retorno concluído"`
	Ocorrencia string `json:"ocorrencia,omitempty" jsonschema:"tarefa com repetição: o dia (AAAA-MM-DD) da ocorrência a reabrir, como veio em listar_agenda"`
}

type AdiarItemAgendaIn struct {
	ID      string `json:"id" jsonschema:"id (uuid) do item próprio ainda não concluído"`
	Minutos int    `json:"minutos" minimum:"1" maximum:"1440" jsonschema:"avisa novamente no sino daqui a tantos minutos (1 a 1440); a nova soneca substitui a que ainda não foi enviada"`
}

type AtribuirItemAgendaIn struct {
	ID         string   `json:"id" jsonschema:"id (uuid) da tarefa, do retorno ou do compromisso próprio"`
	AtribuirA  string   `json:"atribuir_a,omitempty" jsonschema:"tarefa ou retorno: id (uuid) da pessoa que recebe (vazio: remove a atribuição). Consulte pessoas_da_agenda"`
	Convidados []string `json:"convidados,omitempty" maxItems:"200" jsonschema:"compromisso: ids (uuid) das pessoas convidadas, até 30; a lista substitui a atual e vazia remove todas"`
}

type ExcluirItemAgendaIn struct {
	ID         string `json:"id" jsonschema:"id (uuid) do item próprio a excluir"`
	Escopo     string `json:"escopo,omitempty" jsonschema:"item com repetição: so_esta, esta_e_proximas ou todas (padrão: todas)"`
	Ocorrencia string `json:"ocorrencia,omitempty" jsonschema:"item com repetição: o dia (AAAA-MM-DD) da ocorrência, obrigatório em so_esta e esta_e_proximas"`
}

// quandoAgenda lê «AAAA-MM-DD» (dia todo, em Brasília) ou data e hora com fuso.
func quandoAgenda(campo, s string) (t time.Time, diaTodo bool, err error) {
	if d, ok := br.DataISOEm(s, br.Fuso); ok {
		return d, true, nil
	}
	t, err = time.Parse(time.RFC3339, s)
	if err != nil {
		return t, false, apperr.Invalid(map[string]string{campo: "Use AAAA-MM-DD ou data e hora com fuso (2026-12-03T14:00:00-03:00)."})
	}
	return t, false, nil
}

// AgendaVisaoOut é a agenda do MCP: a mesma visão, mais o aviso de lista cortada no teto (ROB-25).
type AgendaVisaoOut struct {
	agenda.AgendaVisao
	AvisoTeto
}

// AgendaHojeOut é o resumo do dia do MCP, mais o aviso de lista cortada no teto (ROB-25b).
type AgendaHojeOut struct {
	agenda.AgendaHoje
	AvisoTeto
}

func addAgenda(b *builder, d Deps) {
	b.em(acesso.IACRM)
	ro := &mcp.ToolAnnotations{ReadOnlyHint: true}
	def(b, &mcp.Tool{Name: "listar_agenda", Description: "Lista a agenda de um intervalo: os itens próprios (compromisso, tarefa, lembrete, retorno) e as camadas do sistema (vendas: validade de orçamento e prazo de entrega; financeiro: vencimentos; aniversários; entregas; visitas; estoque: lotes que vencem; cheques: cheques a depositar na data do bom para; fiscal: certificado que vence, prazo de cancelar nota e pacote do contador; marketing: campanhas agendadas e régua de cobrança; obrigacoes: vencimentos fiscais por regime da loja, só leitura; cadencias: a etapa pendente de cada cadência de contato do vendedor), na ordem do início. São retornadas apenas as camadas que o token pode ver; cada camada indica se está ok, trancada ou indisponível. Exige agenda.ver.", Annotations: ro},
		func(ctx context.Context, in ListarAgendaIn) (AgendaVisaoOut, error) {
			de := in.De
			if de == "" {
				de = br.Hoje()
			}
			ate := in.Ate
			if ate == "" {
				d0, ok := br.DataISOEm(de, br.Fuso)
				if !ok {
					return AgendaVisaoOut{}, apperr.Invalid(map[string]string{"de": br.MsgDataCurta})
				}
				ate = d0.AddDate(0, 0, 6).Format(time.DateOnly)
			}
			f, err := agenda.VisaoAgendaIn{De: de, Ate: ate, Escopo: in.Escopo, Camadas: in.Camadas, Tipos: in.Tipos, Abertos: in.Abertos, LojaID: in.LojaID}.Filtro()
			if err != nil {
				return AgendaVisaoOut{}, err
			}
			v, aviso, err := comAviso(ctx, func(ctx context.Context) (agenda.AgendaVisao, error) { return d.Agenda.Visao(ctx, f) })
			return AgendaVisaoOut{AgendaVisao: v, AvisoTeto: aviso}, err
		})
	def(b, &mcp.Tool{Name: "agenda_de_hoje", Description: "Resumo do dia do titular da chave: os próximos itens (próprios e das camadas) e os contadores de tarefas e retornos em aberto e atrasados. Exige agenda.ver.", Annotations: ro},
		func(ctx context.Context, _ struct{}) (AgendaHojeOut, error) {
			v, aviso, err := comAviso(ctx, d.Agenda.Hoje)
			return AgendaHojeOut{AgendaHoje: v, AvisoTeto: aviso}, err
		})
	if d.Conversa != nil {
		def(b, &mcp.Tool{Name: "interpretar_anotacao_agenda", Description: "Transforma uma anotação em português («reunião sexta 15h com Maria», «amanhã 9h dentista», «dia 15 ligar para o fornecedor») em RASCUNHO de item da agenda: tipo, título, dia e hora e o cliente localizado pelo nome (nomes semelhantes são retornados em «candidatos»). Interpretador local, sem IA. NÃO salva nada: para salvar, chame criar_compromisso, criar_tarefa ou criar_lembrete com os dados que o usuário conferiu. Exige agenda.ver (a busca do cliente exige cadastros.clientes.ver).", Annotations: ro},
			func(ctx context.Context, in conversa.AnotarAgendaInput) (conversa.RascunhoAgenda, error) {
				return d.Conversa.AnotarAgenda(ctx, in)
			})
	}
	def(b, &mcp.Tool{Name: "criar_compromisso", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}, Description: "Cria um compromisso na agenda do titular da chave; com «repetir», uma série (diária, semanal, mensal ou anual). Exige agenda.editar."},
		func(ctx context.Context, in CriarCompromissoIn) (agenda.AgendaItem, error) {
			ini, dia, err := quandoAgenda("inicio", in.Inicio)
			if err != nil {
				return agenda.AgendaItem{}, err
			}
			e := agenda.AgendaItemInput{Tipo: agenda.TipoCompromisso, Titulo: in.Titulo, Descricao: in.Descricao, Local: in.Local, Inicio: ini, DiaTodo: dia || in.DiaTodo, Visibilidade: visibilidade(in.Privado), Repetir: in.Repetir}
			if in.Fim != "" {
				fim, _, err := quandoAgenda("fim", in.Fim)
				if err != nil {
					return agenda.AgendaItem{}, err
				}
				e.Fim = &fim
			}
			e.Lembretes = lembreteMin(in.LembreteMin)
			return d.Agenda.Criar(ctx, e)
		})
	def(b, &mcp.Tool{Name: "criar_tarefa", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}, Description: "Cria uma tarefa (com caixa de concluir) na agenda do titular da chave, podendo vinculá-la a um lançamento, compra, item ou nota (origem_tipo e origem_id); com «repetir», uma tarefa que se repete (cada ocorrência é concluída individualmente). Exige agenda.editar."},
		func(ctx context.Context, in CriarTarefaIn) (agenda.AgendaItem, error) {
			ini, dia, err := quandoAgenda("prazo", in.Prazo)
			if err != nil {
				return agenda.AgendaItem{}, err
			}
			e := agenda.AgendaItemInput{Tipo: agenda.TipoTarefa, Titulo: in.Titulo, Descricao: in.Descricao, Inicio: ini, DiaTodo: dia, Visibilidade: visibilidade(in.Privado), Repetir: in.Repetir}
			if in.AtribuirA != "" {
				//uid:ok erro por campo (apperr.Invalid com o nome do campo e texto próprio), não InvalidMsg «campo inválido»; trocar mudaria a resposta (regra 11)
				u, err := uuid.Parse(in.AtribuirA)
				if err != nil {
					return agenda.AgendaItem{}, apperr.Invalid(map[string]string{"atribuir_a": "Identificador inválido."})
				}
				e.AtribuirA = &u
			}
			if in.OrigemID != "" || in.OrigemTipo != "" {
				//uid:ok erro por campo (apperr.Invalid com o nome do campo e texto próprio), não InvalidMsg «campo inválido»; trocar mudaria a resposta (regra 11)
				o, err := uuid.Parse(in.OrigemID)
				if err != nil {
					return agenda.AgendaItem{}, apperr.Invalid(map[string]string{"origem_id": "Identificador inválido."})
				}
				e.OrigemID, e.OrigemTipo = &o, in.OrigemTipo
			}
			return d.Agenda.Criar(ctx, e)
		})
	def(b, &mcp.Tool{Name: "responder_convite_agenda", Description: "Aceita ou recusa uma tarefa que outra pessoa atribuiu ao titular da chave, ou um convite para compromisso; avisa o solicitante no sino. Responde apenas pelo próprio usuário. Exige agenda.ver.", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false), IdempotentHint: true}},
		func(ctx context.Context, in ResponderConviteAgendaIn) (agenda.AgendaItem, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return agenda.AgendaItem{}, err
			}
			return d.Agenda.Responder(ctx, id, agenda.AgendaRespostaInput{Resposta: in.Resposta})
		})
	def(b, &mcp.Tool{Name: "disponibilidade_agenda", Description: "Faixas ocupadas das pessoas num dia (compromissos próprios e convidados que não foram recusados), para localizar um horário livre. Exige agenda.ver; a agenda de outras pessoas exige agenda.equipe.ver.", Annotations: ro},
		func(ctx context.Context, in DisponibilidadeAgendaIn) (agenda.AgendaDisponibilidade, error) {
			f, err := agenda.VisaoAgendaIn{Pessoas: in.Pessoas}.Filtro()
			if err != nil {
				return agenda.AgendaDisponibilidade{}, err
			}
			return d.Agenda.Disponibilidade(ctx, f.Pessoas, in.Dia)
		})
	def(b, &mcp.Tool{Name: "criar_lembrete", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}, Description: "Cria um lembrete na agenda do titular da chave: avisa no sino na hora marcada. Exige agenda.editar."},
		func(ctx context.Context, in CriarLembreteIn) (agenda.AgendaItem, error) {
			ini, dia, err := quandoAgenda("quando", in.Quando)
			if err != nil {
				return agenda.AgendaItem{}, err
			}
			zero := 0
			return d.Agenda.Criar(ctx, agenda.AgendaItemInput{Tipo: agenda.TipoLembrete, Titulo: in.Titulo, Descricao: in.Descricao, Inicio: ini, DiaTodo: dia, Visibilidade: visibilidade(in.Privado), Lembretes: lembreteMin(&zero)})
		})
	def(b, &mcp.Tool{Name: "agendar_retorno", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}, Description: "Agenda um retorno de contato a um cliente, opcionalmente vinculado ao orçamento ou à venda de origem. Exige agenda.editar."},
		func(ctx context.Context, in AgendarRetornoIn) (agenda.AgendaItem, error) {
			//uid:ok erro por campo (apperr.Invalid com o nome do campo e texto próprio), não InvalidMsg «campo inválido»; trocar mudaria a resposta (regra 11)
			cli, err := uuid.Parse(in.ClienteID)
			if err != nil {
				return agenda.AgendaItem{}, apperr.Invalid(map[string]string{"cliente_id": "Identificador inválido."})
			}
			ini, dia, err := quandoAgenda("quando", in.Quando)
			if err != nil {
				return agenda.AgendaItem{}, err
			}
			titulo := in.Titulo
			if titulo == "" {
				titulo = "Retornar para o cliente"
			}
			e := agenda.AgendaItemInput{Tipo: agenda.TipoRetorno, Titulo: titulo, Descricao: in.Descricao, Inicio: ini, DiaTodo: dia, PessoaID: &cli}
			if in.OrigemID != "" {
				//uid:ok erro por campo (apperr.Invalid com o nome do campo e texto próprio), não InvalidMsg «campo inválido»; trocar mudaria a resposta (regra 11)
				o, err := uuid.Parse(in.OrigemID)
				if err != nil {
					return agenda.AgendaItem{}, apperr.Invalid(map[string]string{"origem_id": "Identificador inválido."})
				}
				e.OrigemID, e.OrigemTipo = &o, in.OrigemTipo
			}
			return d.Agenda.Criar(ctx, e)
		})
	def(b, &mcp.Tool{Name: "concluir_item_agenda", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}, Description: "Conclui uma tarefa ou um retorno da agenda, com o resultado. Exige agenda.editar."},
		func(ctx context.Context, in ConcluirItemAgendaIn) (agenda.AgendaItem, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return agenda.AgendaItem{}, err
			}
			return d.Agenda.Concluir(ctx, id, agenda.AgendaConcluirInput{Resultado: in.Resultado, Ocorrencia: in.Ocorrencia})
		})
	def(b, &mcp.Tool{Name: "ver_item_agenda", Description: "Devolve um item da agenda (compromisso, tarefa, lembrete ou retorno) com participantes, lembretes, repetição e origem. O de outra pessoa exige agenda.equipe.ver (o privado volta como «Ocupado»). Exige agenda.ver.", Annotations: ro},
		func(ctx context.Context, in VerItemAgendaIn) (agenda.AgendaItem, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return agenda.AgendaItem{}, err
			}
			return d.Agenda.Obter(ctx, id)
		})
	def(b, &mcp.Tool{Name: "agenda_por_origem", Description: "Lista as tarefas e retornos da agenda vinculados a um registro (lançamento, compra, item ou nota), abertos e feitos, de qualquer data: as «Tarefas desta conta». Apenas os da agenda do titular da chave (os próprios e os atribuídos). Exige agenda.ver.", Annotations: ro},
		func(ctx context.Context, in AgendaPorOrigemIn) (agenda.AgendaPorOrigem, error) {
			itens, err := d.Agenda.PorOrigem(ctx, in.OrigemTipo, in.OrigemID)
			return agenda.AgendaPorOrigem{Itens: itens}, err
		})
	def(b, &mcp.Tool{Name: "pessoas_da_agenda", Description: "Lista as pessoas da empresa que têm agenda (id e nome), para escolher no escopo equipe de listar_agenda, em disponibilidade_agenda, em criar_tarefa (atribuir_a) e em atribuir_item_agenda. Exige agenda.equipe.ver ou agenda.atribuir.", Annotations: ro},
		func(ctx context.Context, _ struct{}) (AgendaPessoasOut, error) {
			l, err := d.Agenda.Pessoas(ctx)
			return AgendaPessoasOut{Pessoas: l}, err
		})
	def(b, &mcp.Tool{Name: "ver_estado_agenda_ical", Description: "Informa se o usuário tem um link ativo para assinar a agenda no calendário do celular (ativo, criado_em e ultimo_acesso_em). Nunca retorna o link: ele é um segredo, e gerar ou revogar é feito pela tela. Aplica-se ao link do usuário que criou a chave. Exige agenda.ver.", Annotations: ro},
		func(ctx context.Context, _ struct{}) (agenda.IcalEstado, error) {
			return d.Agenda.IcalEstado(ctx)
		})
	def(b, &mcp.Tool{Name: "alterar_item_agenda", Description: "Altera um item próprio da agenda (apenas os campos preenchidos; enviar inicio e fim reagenda). Em item com repetição, escopo e ocorrencia definem se a alteração se aplica à série, a esta ocorrência ou a esta e às próximas. Apenas o criador do item pode alterá-lo. Exige agenda.editar.", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false), IdempotentHint: true}},
		func(ctx context.Context, in AlterarItemAgendaIn) (agenda.AgendaItem, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return agenda.AgendaItem{}, err
			}
			a := agenda.AgendaItemAlteracao{Titulo: in.Titulo, Descricao: in.Descricao, Local: in.Local, SemFim: in.SemFim, DiaTodo: in.DiaTodo, Repetir: in.Repetir, Escopo: in.Escopo, Ocorrencia: in.Ocorrencia}
			if in.Inicio != "" {
				ini, dia, err := quandoAgenda("inicio", in.Inicio)
				if err != nil {
					return agenda.AgendaItem{}, err
				}
				a.Inicio = &ini
				if dia && a.DiaTodo == nil {
					a.DiaTodo = &dia
				}
			}
			if in.Fim != "" {
				fim, _, err := quandoAgenda("fim", in.Fim)
				if err != nil {
					return agenda.AgendaItem{}, err
				}
				a.Fim = &fim
			}
			if a.LojaID, err = uidPonteiro(in.LojaID, "loja_id"); err != nil {
				return agenda.AgendaItem{}, err
			}
			if a.PessoaID, err = uidPonteiro(in.ClienteID, "cliente_id"); err != nil {
				return agenda.AgendaItem{}, err
			}
			if in.Visibilidade != "" {
				a.Visibilidade = &in.Visibilidade
			}
			switch {
			case in.SemLembrete:
				vazio := []agenda.AgendaLembrete{}
				a.Lembretes = &vazio
			case in.LembreteMin != nil:
				l := lembreteMin(in.LembreteMin)
				a.Lembretes = &l
			}
			return d.Agenda.Alterar(ctx, id, a)
		})
	def(b, &mcp.Tool{Name: "reabrir_item_agenda", Description: "Reabre uma tarefa ou um retorno concluído (em tarefa com repetição, a ocorrência pelo dia). Exige agenda.editar.", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false), IdempotentHint: true}},
		func(ctx context.Context, in ReabrirItemAgendaIn) (agenda.AgendaItem, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return agenda.AgendaItem{}, err
			}
			return d.Agenda.ReabrirOcorrencia(ctx, id, in.Ocorrencia)
		})
	def(b, &mcp.Tool{Name: "adiar_item_agenda", Description: "Adia o aviso de um item próprio ainda não concluído: avisa novamente no sino daqui a alguns minutos (a nova soneca substitui a que ainda não foi enviada). Só quem criou o item adia. Exige agenda.editar.", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}},
		func(ctx context.Context, in AdiarItemAgendaIn) (agenda.AgendaItem, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return agenda.AgendaItem{}, err
			}
			return d.Agenda.Soneca(ctx, id, agenda.AgendaSonecaInput{Minutos: in.Minutos})
		})
	def(b, &mcp.Tool{Name: "atribuir_item_agenda", Description: "Atribui uma tarefa ou retorno próprio a uma pessoa da empresa (atribuir_a) ou convida pessoas para um compromisso próprio (convidados; a lista substitui a atual). O usuário é avisado no sino e aceita ou recusa. Apenas o criador do item pode atribuir. Exige agenda.editar e agenda.atribuir.", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false), IdempotentHint: true}},
		func(ctx context.Context, in AtribuirItemAgendaIn) (agenda.AgendaItem, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return agenda.AgendaItem{}, err
			}
			e := agenda.AgendaParticipantesInput{}
			if e.AtribuirA, err = uidPonteiro(in.AtribuirA, "atribuir_a"); err != nil {
				return agenda.AgendaItem{}, err
			}
			for _, c := range in.Convidados {
				u, err := uid(c, "convidados")
				if err != nil {
					return agenda.AgendaItem{}, err
				}
				e.Convidados = append(e.Convidados, u)
			}
			return d.Agenda.AtribuirOuConvidar(ctx, id, e)
		})
	def(b, &mcp.Tool{Name: "excluir_item_agenda", Description: "Exclui um item próprio da agenda (compromisso, tarefa, lembrete ou retorno); em item com repetição, escopo e ocorrencia definem se é excluída a série, esta ocorrência ou esta e as próximas. Não há como recuperar. Apenas o criador do item pode excluí-lo. Exige agenda.editar.", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(true)}},
		func(ctx context.Context, in ExcluirItemAgendaIn) (ExcluidoOut, error) {
			return excluirAux(in.ID, func(id uuid.UUID) error { return d.Agenda.ExcluirOcorrencia(ctx, id, in.Escopo, in.Ocorrencia) })
		})
}

func visibilidade(privado bool) string {
	if privado {
		return "privado"
	}
	return "equipe"
}

// lembreteMin: nil mantém o padrão das preferências (lista omitida); um valor vira um único lembrete no sino.
func lembreteMin(m *int) []agenda.AgendaLembrete {
	if m == nil {
		return nil
	}
	return []agenda.AgendaLembrete{{AntesMin: *m, Canal: "sino"}}
}
