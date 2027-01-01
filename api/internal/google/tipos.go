package google

import (
	"time"

	"github.com/google/uuid"
)

// Os nomes dos tipos viram schema do OpenAPI e precisam ser únicos no projeto: por isso o prefixo Google.

// GoogleStatus é a situação da ligação da pessoa com o Google (a dela, nunca a de outra pessoa).
type GoogleStatus struct {
	Disponivel          bool       `json:"disponivel" doc:"O aplicativo do Nitrous no Google está configurado neste servidor. Falso: «aguardando credenciais», não é possível conectar"`
	Provedor            string     `json:"provedor" doc:"Calendário conectado pelo usuário: google ou microsoft (Outlook). Vazio quando não há conta conectada. Cada usuário conecta um por vez"`
	DisponivelMicrosoft bool       `json:"disponivel_microsoft" doc:"O aplicativo do Nitrous na Microsoft (Azure) está configurado neste servidor. Falso: o Outlook mostra «aguardando credenciais»"`
	Conectado           bool       `json:"conectado" doc:"O usuário tem uma conta Google conectada (ativa ou a reconectar)"`
	Estado              string     `json:"estado" enum:"desconectado,ativo,reconectar" doc:"reconectar: o Google recusou a renovação (o usuário revogou o acesso ou alterou a senha); conectar novamente"`
	Conta               string     `json:"conta" doc:"E-mail da conta conectada (Google ou Outlook)"`
	ConexaoID           *uuid.UUID `json:"conexao_id" required:"false" doc:"Conexão da Central de integrações (o cartão «Google Agenda e Planilhas»)"`
	EnviarAgenda        bool       `json:"enviar_agenda" doc:"A agenda do Nitrous aparece no calendário «Nitrous» do Google"`
	TrazerOcupado       bool       `json:"trazer_ocupado" doc:"Os compromissos do Google são exibidos na agenda como «Ocupado» (só o horário)"`
	PodeAgenda          bool       `json:"pode_agenda" doc:"O usuário tem permissão de usar a Agenda (sem ela, só as planilhas funcionam)"`
	UltimaSyncEm        *time.Time `json:"ultima_sync_em" required:"false"`
	UltimoErro          string     `json:"ultimo_erro" doc:"Motivo da última falha, em português e sem dado sensível; vazio quando não há falha"`
	Ocupados            int        `json:"ocupados" doc:"Blocos «Ocupado» importados do Google na última sincronização"`
	Eventos             int        `json:"eventos" doc:"Eventos do Nitrous que estão no calendário «Nitrous» do provedor"`
}

// GooglePreferenciasEntrada é o que a pessoa escolhe depois de conectar.
type GooglePreferenciasEntrada struct {
	EnviarAgenda  bool `json:"enviar_agenda" doc:"Mostrar a agenda do Nitrous no Google Agenda"`
	TrazerOcupado bool `json:"trazer_ocupado" doc:"Importar os compromissos do Google como «Ocupado» (só o horário, sem título nem detalhes)"`
}

// GoogleSincronizacao é o resultado de «Sincronizar agora».
type GoogleSincronizacao struct {
	Criados     int          `json:"criados"`
	Atualizados int          `json:"atualizados"`
	Apagados    int          `json:"apagados"`
	Ocupados    int          `json:"ocupados" doc:"Blocos «Ocupado» importados do Google"`
	Pendentes   int          `json:"pendentes" doc:"Alterações adiadas para a próxima sincronização (limite de chamadas por sincronização)"`
	Status      GoogleStatus `json:"status"`
}

// GooglePlanilha é o destino «planilha Google» de um relatório agendado.
type GooglePlanilha struct {
	Ativo      bool       `json:"ativo" doc:"A cada envio, o relatório também atualiza uma planilha na conta Google do responsável pelo agendamento"`
	PodeUsar   bool       `json:"pode_usar" doc:"O usuário tem uma conta Google conectada e ativa"`
	URL        string     `json:"url" doc:"Endereço da planilha (vazio até a primeira entrega)"`
	UltimaEm   *time.Time `json:"ultima_em" required:"false"`
	UltimoErro string     `json:"ultimo_erro"`
}

// GooglePlanilhaEntrada liga ou desliga a planilha de um agendamento.
type GooglePlanilhaEntrada struct {
	Ativo bool `json:"ativo"`
}
