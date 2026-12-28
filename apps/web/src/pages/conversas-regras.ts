// Regras, consultas e ações compartilhadas de Conversas do WhatsApp (computador, tablet e celular — CEL-08).
import { keepPreviousData, useQuery, useQueryClient } from "@tanstack/react-query";
import { useEstadoDaTela, useRascunhoDaTela, useReiniciarNaTela } from "../lib/estado-da-tela";
import { diaHoraBR, horaBR, maskPhone } from "../lib/format";
import { msgErro } from "../lib/erro";
import { api } from "../lib/session";
import { useToast } from "../ui/ui";
import { useAcaoUnica } from "../ui/useAcaoUnica";
import type { ArquivoConversa } from "./ConversasArquivo";

export type ConversaItem = {
  id: string;
  contato: string;
  nome: string;
  pessoa_id: string | null;
  previa: string;
  nao_lidas: number;
  ultima_em: string;
  janela_ate: string | null;
  arquivada: boolean;
  consentimento: "concedido" | "revogado" | "nenhum";
  ia_estado: "auto" | "precisa_atendente" | "humano";
  ia_motivo: string;
  whatsapp_oficial?: boolean;
};

export type DecisaoIA = {
  id: string;
  decisao: "processando" | "respondeu" | "encaminhou" | "ignorou";
  motivo: string;
  ferramentas: string[];
  custo_microusd: number;
  criado_em: string;
};

export type MensagemConversa = {
  id: string;
  direcao: "entrada" | "saida";
  tipo: string;
  texto: string;
  estado: string;
  erro: string;
  autor: string;
  criado_em: string;
  arquivo?: ArquivoConversa;
};

export type PaginaConversas = { items: ConversaItem[]; total: number; nao_lidas: number };
export type DetalheConversa = ConversaItem & { mensagens: MensagemConversa[]; decisoes_ia: DecisaoIA[] };

export const ESTADO_MENSAGEM: Record<string, string> = {
  pendente: "Na fila",
  em_andamento: "Enviando",
  enviada: "Enviada",
  entregue: "Entregue",
  lida: "Lida",
  morta: "Falhou",
  bloqueada: "Retida",
};

export const quandoConversa = (iso: string) => (new Date(iso).toDateString() === new Date().toDateString() ? horaBR(iso) : diaHoraBR(iso));

// o contato é E.164 sem o «+» (55 + DDD + número)
export const foneConversa = (c: string) => (c.length === 13 && c.startsWith("55") ? maskPhone(c.slice(2)) : c);

export const MOTIVO_IA: Record<string, string> = {
  pediu_humano: "o cliente pediu uma pessoa",
  reclamacao: "reclamação",
  negociacao: "negociação de preço ou desconto",
  pagamento: "pagamento ou cobrança",
  nao_sei: "dúvida que a IA não soube responder",
  outro: "pedido que a IA não pode atender",
  limite: "limite de respostas automáticas do dia",
  teto: "limite de gasto da IA",
  anexo: "imagem, áudio ou documento",
  erro_ia: "IA indisponível",
  fora_do_horario: "fora do horário das respostas automáticas",
  silencio_do_canal: "horário de silêncio do canal",
  saiu: "o cliente pediu para sair",
  ia_desligada: "IA da empresa desativada",
  sem_provedor: "IA não configurada",
  canal_recusou: "o canal recusou o envio",
};

export const FERRAMENTA_IA: Record<string, string> = {
  buscar_produtos: "preços e estoque",
  informacoes_loja: "dados da loja",
  meus_pedidos: "pedidos do cliente",
  encaminhar_atendente: "encaminhamento",
};

export const textoDecisaoIA = (d: DecisaoIA) => {
  const motivo = MOTIVO_IA[d.motivo] ?? d.motivo;
  const usou = d.ferramentas.length ? ` (consultou ${[...new Set(d.ferramentas)].map((f) => FERRAMENTA_IA[f] ?? f).join(", ")})` : "";
  if (d.decisao === "respondeu") return `A IA respondeu${usou}.`;
  if (d.decisao === "encaminhou") return `A IA encaminhou a uma pessoa: ${motivo}${usou}.`;
  if (d.decisao === "processando") return "A IA está preparando uma resposta…";
  return `A IA não respondeu: ${motivo}.`;
};

export function useConversasListaQuery(b: string, naoLidas: boolean, arquivadas: boolean, precisa: boolean, pagina: number) {
  return useQuery({
    queryKey: ["conversas", b, naoLidas, arquivadas, precisa, pagina],
    queryFn: () =>
      api.call(
        api.client.GET("/conversas", {
          params: { query: { busca: b || undefined, nao_lidas: naoLidas, arquivadas, precisa_atendente: precisa || undefined, page: pagina, per_page: 30 } },
        }),
      ) as Promise<PaginaConversas>,
    refetchInterval: 8_000,
    placeholderData: keepPreviousData,
  });
}

export function useDetalheConversaQuery(id: string) {
  return useQuery({
    queryKey: ["conversa", id],
    queryFn: () => api.call(api.client.GET("/conversas/{id}", { params: { path: { id } } })) as Promise<DetalheConversa>,
    refetchInterval: 5_000,
  });
}

/** Rascunho e janelas do fio: valem para a conversa aberta e sobrevivem à troca de vista; outra conversa começa em branco. */
export function useEstadoDoFio(id: string) {
  const [texto, setTexto, limparEnviado] = useRascunhoDaTela("conversas:rascunho", id);
  const [modalModelo, setModalModelo] = useEstadoDaTela("conversas:modelo", false);
  const [lendo, setLendo] = useEstadoDaTela<{ id: string; mime: string } | null>("conversas:lendo", null);
  useReiniciarNaTela("conversas:fio", id, () => {
    setModalModelo(false);
    setLendo(null);
  });
  return [texto, setTexto, modalModelo, setModalModelo, lendo, setLendo, limparEnviado] as const;
}

export function useAcoesConversaFio(id: string, texto: string, limparEnviado: (enviado: string) => void, onVoltar: () => void) {
  const qc = useQueryClient();
  const toast = useToast();

  // em comum às duas vistas: trocar de vista no meio do envio não libera o botão de novo
  // uma lista: o envio de outra conversa não libera o botão de uma que ainda espera a resposta
  const [emEnvio, setEmEnvio] = useEstadoDaTela<string[]>("conversas:enviando", []);
  const { executar: enviar, ocupado } = useAcaoUnica(async () => {
    const t = texto.trim();
    if (!t || emEnvio.includes(id)) return;
    setEmEnvio((ids) => [...ids, id]);
    try {
      await api.call(api.client.POST("/conversas/{id}/responder", { params: { path: { id } }, body: { texto: t } }));
      limparEnviado(t);
      await Promise.all([qc.invalidateQueries({ queryKey: ["conversa", id] }), qc.invalidateQueries({ queryKey: ["conversas"] })]);
    } catch (e) {
      toast(msgErro(e, "Não foi possível enviar."), "erro");
    } finally {
      setEmEnvio((ids) => ids.filter((x) => x !== id));
    }
  });
  const enviando = ocupado || emEnvio.includes(id);

  async function definirIA(estado: "auto" | "humano") {
    try {
      await api.call(api.client.POST("/conversas/{id}/ia", { params: { path: { id } }, body: { estado } }));
      await Promise.all([qc.invalidateQueries({ queryKey: ["conversa", id] }), qc.invalidateQueries({ queryKey: ["conversas"] })]);
      toast(estado === "auto" ? "A conversa voltou para a IA." : "Você assumiu a conversa.");
    } catch (e) {
      toast(msgErro(e, "Não foi possível alterar o atendimento."), "erro");
    }
  }

  async function arquivar(arquivarFlag: boolean) {
    try {
      await api.call(api.client.POST("/conversas/{id}/arquivar", { params: { path: { id } }, body: { arquivar: arquivarFlag } }));
      await qc.invalidateQueries({ queryKey: ["conversas"] });
      toast(arquivarFlag ? "Conversa arquivada." : "Conversa reaberta.");
      if (arquivarFlag) onVoltar();
    } catch (e) {
      toast(msgErro(e, "Não foi possível arquivar."), "erro");
    }
  }

  return { enviar, enviando, definirIA, arquivar };
}
