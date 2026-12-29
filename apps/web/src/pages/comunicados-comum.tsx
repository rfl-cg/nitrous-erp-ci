// Comunicados (LX-12): o card de um comunicado recebido, usado pela tela «Comunicados» e pelo destaque do painel inicial.
import "./comunicados.css";
import { Check, Megaphone, Paperclip, SealCheck } from "@phosphor-icons/react";
import type { Schemas } from "@nitrous/api-client";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { fmtDiaHora } from "../lib/datas";
import { msgErro } from "../lib/erro";
import { api } from "../lib/session";
import { quando } from "../shell/notificacoes-comum";
import { useBaixarArquivo } from "../ui/useBaixarArquivo";
import { useToast } from "../ui/ui";

export type ComunicadoRecebido = Schemas["ComunicadoRecebido"];

export const COMUNICADOS_KEY = ["comunicados"] as const;

/** Confirmar a leitura ou marcar como lido; atualiza as listas, o selo e a lista do sino. */
export function useLeituraComunicado() {
  const qc = useQueryClient();
  const toast = useToast();
  const atualizar = () => Promise.all([qc.invalidateQueries({ queryKey: COMUNICADOS_KEY }), qc.invalidateQueries({ queryKey: ["notificacoes"] })]);
  const erro = (e: unknown) => toast(msgErro(e, "Não foi possível registrar. Tente novamente."), "erro");
  const confirmar = useMutation({
    mutationFn: (id: string) => api.call(api.client.POST("/comunicados/{id}/confirmar", { params: { path: { id } } })),
    onSuccess: async () => {
      await atualizar();
      toast("Leitura confirmada.");
    },
    onError: erro,
  });
  const lida = useMutation({
    mutationFn: (id: string) => api.call(api.client.POST("/comunicados/{id}/lida", { params: { path: { id } } })),
    onSuccess: atualizar,
    onError: erro,
  });
  return { confirmar, lida };
}

export function AnexoComunicado({ a }: { a: { id: string; nome: string } }) {
  const { baixar, baixando } = useBaixarArquivo();
  return (
    <button
      type="button"
      className="chip on com-anexo"
      disabled={baixando}
      onClick={() => baixar(`/anexos/${a.id}`, { nomeArquivo: () => a.nome, falha: "Não foi possível baixar o anexo." })}
      data-testid="comunicado-anexo"
    >
      <Paperclip className="ic s" /> {a.nome}
    </button>
  );
}

/** Um comunicado recebido: em destaque até ser lido (ou confirmado, quando exige). `resumo` encurta o texto e leva à tela completa. */
export function CartaoComunicado({ c, resumo }: { c: ComunicadoRecebido; resumo?: boolean }) {
  const { confirmar, lida } = useLeituraComunicado();
  const ocupado = confirmar.isPending || lida.isPending;
  return (
    <article className={`com-card ${c.pendente ? "pendente" : ""}`} data-testid="comunicado-card" data-pendente={c.pendente} aria-label={`Comunicado: ${c.titulo}`}>
      <span className="ni-ic t-warn" aria-hidden>
        <Megaphone className="ic" />
      </span>
      <div className="com-corpo">
        <h3>{c.titulo}</h3>
        <small className="com-meta">
          {[c.autor_nome && `de ${c.autor_nome}`, quando(c.publicado_em), c.exige_confirmacao && "pede confirmação de leitura"].filter(Boolean).join(" · ")}
        </small>
        <p className={`com-texto ${resumo ? "resumo" : ""}`}>{c.texto}</p>
        {c.anexos.length > 0 && (
          <div className="com-anexos">
            {c.anexos.map((a) => (
              <AnexoComunicado key={a.id} a={a} />
            ))}
          </div>
        )}
        <div className="com-acoes">
          {c.exige_confirmacao && !c.confirmado_em && (
            <button type="button" className="btn primary" onClick={() => confirmar.mutate(c.id)} disabled={ocupado} data-testid="comunicado-confirmar">
              <SealCheck className="ic" /> Confirmar leitura
            </button>
          )}
          {!c.exige_confirmacao && !c.lido_em && (
            <button type="button" className="btn" onClick={() => lida.mutate(c.id)} disabled={ocupado} data-testid="comunicado-lido">
              <Check className="ic" /> Marcar como lido
            </button>
          )}
          {c.confirmado_em && (
            <small className="com-ok" data-testid="comunicado-confirmado">
              <SealCheck className="ic s" /> Leitura confirmada em {fmtDiaHora(c.confirmado_em)}
            </small>
          )}
          {!c.exige_confirmacao && c.lido_em && <small className="com-ok">Lido em {fmtDiaHora(c.lido_em)}</small>}
          {resumo && (
            <Link to={"/comunicados" as never} className="btn ghost">
              Abrir
            </Link>
          )}
        </div>
      </div>
    </article>
  );
}
