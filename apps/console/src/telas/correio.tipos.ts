// Formatos das rotas /v1/plataforma/correio (CD-35).

export type CorreioEndereco = { id: string; local: string; nome: string; endereco: string; ativo: boolean; assinatura: string };

export type CorreioConfiguracao = {
  recebimento_configurado: boolean;
  envio_ligado: boolean;
  enderecos: CorreioEndereco[];
  nao_lidas: Record<string, number>;
  ocupado_bytes: number;
  teto_bytes: number;
};

export type CorreioConversa = {
  id: string;
  caixa: string;
  participante: string;
  participante_nome: string;
  assunto: string;
  estado: "nova" | "aberta" | "arquivada" | "descartada";
  empresa_id?: string;
  chamado_id?: string;
  mensagens: number;
  anexos: number;
  ultima_mensagem_em: string;
};

export type CorreioPagina = { items: CorreioConversa[]; total: number; page: number; per_page: number };

export type CorreioAnexo = { id: string; nome: string; tipo: string; aviso: "" | "executavel" | "macro" | "pagina" | "compactado"; tamanho: number };

export type CorreioMensagem = {
  id: string;
  sentido: "entrada" | "saida";
  de: string;
  de_nome: string;
  para: string;
  cc: string;
  reply_to: string;
  assunto: string;
  texto: string;
  leitura: "completa" | "parcial" | "ilegivel" | "grande_demais" | "sem_espaco";
  estado_envio: string;
  recebida_em: string;
  anexos: CorreioAnexo[];
  remetente_confirmado: boolean;
  responder_para: string;
  reply_to_difere: boolean;
  agendada_para?: string;
  enviada_em?: string;
  erro_envio: "" | "bloqueio_provedor" | "nao_enviado" | "incerto";
};

export type CorreioDetalhe = { conversa: CorreioConversa; itens: CorreioMensagem[] };
export type CorreioEnviado = { id: string; conversa_id: string; estado: string; erro_envio: string };
export type CorreioModelo = { id: string; nome: string; assunto: string; texto: string };
export type CorreioBloqueio = { id: string; remetente: string; motivo: string; recusadas: number };
export type CorreioChamadoPrevia = { disponivel: boolean; motivo: string; empresas: { id: string; nome: string }[]; assunto: string; texto: string };
