// Regras, consultas e ações compartilhadas de Perguntas e Mensagens dos canais (computador, tablet e celular — CEL-08).
import { keepPreviousData, useIsMutating, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { msgErro } from "../../lib/erro";
import { useEstadoDaTela, useReiniciarNaTela } from "../../lib/estado-da-tela";
import { api } from "../../lib/session";
import { useToast } from "../../ui/ui";
import { POR_PAGINA, type Conversa } from "./comum";

export type AbaPerguntas = "perguntas" | "mensagens" | "respondidas";

// Espelham as regras do servidor (canais.ContatoNoTexto), só para avisar enquanto se escreve; quem decide é o servidor.
const RE_EMAIL = /[\w.+-]+@[\w-]+\.[\w.-]+/;
const RE_URL = /(https?:\/\/|www\.|\b[a-z0-9-]{2,}\.(com|net|org|br|me|io|app|link|ly)\b)/i;
const RE_TEL = /(\+?\d[\s().-]*){10,}/;
const RE_REDE = /\b(whats(app)?|zap(zap)?|telegram|insta(gram)?|facebook|direct)\b/i;

export function contatoNoTexto(t: string): string {
  if (RE_EMAIL.test(t)) return "e-mail";
  if (RE_URL.test(t)) return "endereço de site";
  if (RE_TEL.test(t)) return "telefone";
  if (RE_REDE.test(t)) return "convite para outro aplicativo de conversa";
  return "";
}

/** Tempo que falta (ou passou) da meta de 24 h de uma pergunta sem resposta. */
export function prazoTexto(iso?: string | null): { texto: string; atrasada: boolean } | null {
  if (!iso) return null;
  const min = Math.round((new Date(iso).getTime() - Date.now()) / 60000);
  const abs = Math.abs(min);
  const dur = abs < 60 ? `${abs} min` : abs < 1440 ? `${Math.round(abs / 60)} h` : `${Math.round(abs / 1440)} d`;
  return min >= 0 ? { texto: `vence em ${dur}`, atrasada: false } : { texto: `atrasada ${dur}`, atrasada: true };
}

/** O texto da resposta em digitação: fica quando a largura troca de vista e zera ao abrir outra pergunta ou conversa. */
export function useRascunhoDaResposta(conversa: string) {
  const [texto, setTexto] = useEstadoDaTela("perguntas:rascunho", "");
  useReiniciarNaTela("perguntas:rascunho", conversa, () => setTexto(""));
  return [texto, setTexto] as const;
}

export function useResumoPerguntasQuery(ativo: boolean) {
  return useQuery({
    queryKey: ["canais", "resumo"],
    enabled: ativo,
    queryFn: () => api.call(api.client.GET("/canais/perguntas/resumo")),
    refetchInterval: 20_000,
  });
}

export function useRespostasRapidasQuery(ativo: boolean) {
  return useQuery({
    queryKey: ["canais", "rapidas"],
    enabled: ativo,
    queryFn: () => api.call(api.client.GET("/canais/respostas-rapidas")),
  });
}

export function usePerguntasCanaisQuery(estado: "sem_resposta" | "respondida", q: string, conta: string, anuncio: string, pagina: number, ativo: boolean) {
  return useQuery({
    queryKey: ["canais", "perguntas", estado, q, conta, anuncio, pagina],
    enabled: ativo,
    queryFn: () =>
      api.call(
        api.client.GET("/canais/perguntas", {
          params: { query: { estado, busca: q || undefined, conta_id: conta || undefined, ext_anuncio_id: anuncio || undefined, page: pagina, per_page: POR_PAGINA } },
        }),
      ),
    placeholderData: keepPreviousData,
    refetchInterval: 20_000,
  });
}

export function useConversasCanaisQuery(q: string, conta: string, pagina: number, ativo: boolean) {
  return useQuery({
    queryKey: ["canais", "conversas", q, conta, pagina],
    enabled: ativo,
    queryFn: () =>
      api.call(
        api.client.GET("/canais/mensagens", {
          params: { query: { busca: q || undefined, conta_id: conta || undefined, page: pagina, per_page: POR_PAGINA } },
        }),
      ),
    placeholderData: keepPreviousData,
    refetchInterval: 20_000,
  });
}

export function useDetalheConversaCanalQuery(c: Conversa) {
  return useQuery({
    queryKey: ["canais", "conversa", c.conta_id, c.ext_pack_id],
    queryFn: () => api.call(api.client.GET("/canais/mensagens/{conta_id}/{pacote}", { params: { path: { conta_id: c.conta_id, pacote: c.ext_pack_id } } })),
    refetchInterval: 20_000,
  });
}

export function useResponderPerguntaCanal(perguntaId: string) {
  const toast = useToast();
  const qc = useQueryClient();
  const mutationKey = ["canais", "responder", perguntaId];
  const emCurso = useIsMutating({ mutationKey }) > 0;
  const responder = useMutation({
    mutationKey,
    mutationFn: (texto: string) => api.call(api.client.POST("/canais/perguntas/{id}/responder", { params: { path: { id: perguntaId } }, body: { texto } })),
    onSuccess: () => {
      toast("Resposta publicada no anúncio.");
      qc.invalidateQueries({ queryKey: ["canais"] });
    },
    onError: (e) => toast(msgErro(e, "Não foi possível publicar a resposta.")),
  });
  // a troca de vista no meio do envio não pode liberar o botão de novo
  return { ...responder, isPending: emCurso || responder.isPending };
}

export function useAcoesConversaCanal(c: Conversa) {
  const toast = useToast();
  const qc = useQueryClient();
  const lida = useMutation({
    mutationFn: () => api.call(api.client.POST("/canais/mensagens/{conta_id}/{pacote}/lida", { params: { path: { conta_id: c.conta_id, pacote: c.ext_pack_id } } })),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["canais"], predicate: (q) => q.queryKey[1] !== "conversa" }),
  });
  const mutationKey = ["canais", "enviar", c.conta_id, c.ext_pack_id];
  const emCurso = useIsMutating({ mutationKey }) > 0;
  const envio = useMutation({
    mutationKey,
    mutationFn: (texto: string) => api.call(api.client.POST("/canais/mensagens/{conta_id}/{pacote}/enviar", { params: { path: { conta_id: c.conta_id, pacote: c.ext_pack_id } }, body: { texto } })),
    onSuccess: () => {
      toast("Mensagem enviada ao comprador.");
      qc.invalidateQueries({ queryKey: ["canais"] });
    },
    onError: (e) => toast(msgErro(e, "Não foi possível enviar a mensagem.")),
  });
  return { lida, enviar: { ...envio, isPending: emCurso || envio.isPending } };
}
