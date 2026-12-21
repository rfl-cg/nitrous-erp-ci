import { msgErroSimples } from "../../../lib/erro";
import { useQueryClient } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";
import { useState } from "react";
import { api } from "../../../lib/session";
import { Field, Modal, Select, useConfirm, useToast } from "../../../ui/ui";
import { useBaixarArquivo } from "../../../ui/useBaixarArquivo";
import { EmailModal } from "../EmailModal";
import { abrirDANFSe, MOTIVOS_CANCELAMENTO, type NotaServico } from "./comum";
import { contagem } from "../../../lib/format";

/** Emitir, consultar, cancelar, duplicar, excluir, XML e DANFSe: o mesmo comportamento na lista e na visualização. */
export function useAcoesNfse() {
  const qc = useQueryClient();
  const toast = useToast();
  const nav = useNavigate();
  const { confirm, node: nodeConfirm } = useConfirm();
  const [cancelando, setCancelando] = useState<{ id: string; numero: number } | null>(null);
  const [motivo, setMotivo] = useState("2");
  const [justificativa, setJustificativa] = useState("");
  const [enviando, setEnviando] = useState(false);
  const [emailando, setEmailando] = useState<{ id: string; numero: number; padrao?: string } | null>(null);

  const invalidar = (id?: string) => {
    qc.invalidateQueries({ queryKey: ["nfse-notas"] });
    qc.invalidateQueries({ queryKey: ["nfse-eventos"] });
    qc.invalidateQueries({ queryKey: ["nfse-envios"] });
    if (id) qc.invalidateQueries({ queryKey: ["nfse-nota", id] });
  };
  const falha = (e: unknown, padrao: string) => toast(msgErroSimples(e, padrao), "erro");
  const { baixar, baixando } = useBaixarArquivo();

  /** Mostra o resultado da emissão ou da consulta: aprovada, reprovada ou resultado incerto. */
  const resultado = (n: NotaServico, ok: string) => {
    if (n.status === "reprovada") toast(`NFS-e nº ${n.numero} reprovada: ${n.motivo || "veja os detalhes da nota"}`, "erro");
    else if (n.status === "enviando") toast(`NFS-e nº ${n.numero}: a Sefin ainda não respondeu. Use Consultar antes de enviar de novo.`, "erro");
    else toast(ok);
  };

  const emitir = async (id: string, numero: number, producao: boolean) => {
    if (producao && !(await confirm(`Emitir a NFS-e nº ${numero}?`, "O ambiente é de produção: a nota tem valor fiscal e só se desfaz com o cancelamento.", "Emitir"))) return null;
    try {
      const n = await api.call(api.client.POST("/fiscal/nfse/{id}/emitir", { params: { path: { id } } }));
      invalidar(id);
      resultado(n, `NFS-e nº ${n.numero} emitida`);
      return n;
    } catch (e) {
      falha(e, "Não foi possível emitir agora.");
      invalidar(id);
      return null;
    }
  };

  const consultar = async (id: string) => {
    try {
      const n = await api.call(api.client.POST("/fiscal/nfse/{id}/consultar", { params: { path: { id } } }));
      invalidar(id);
      resultado(n, `Situação atualizada: ${n.status}`);
      return n;
    } catch (e) {
      falha(e, "Não foi possível consultar agora.");
      return null;
    }
  };

  const duplicar = async (id: string) => {
    try {
      const n = await api.call(api.client.POST("/fiscal/nfse/{id}/duplicar", { params: { path: { id } } }));
      invalidar();
      toast(`Rascunho nº ${n.numero} criado`);
      nav({ to: "/fiscal/nfse/$id/editar", params: { id: n.id } });
    } catch (e) {
      falha(e, "Não foi possível duplicar.");
    }
  };

  const excluir = async (ids: string[]) => {
    if (!(await confirm(`Excluir ${ids.length === 1 ? "o rascunho" : `${ids.length} rascunhos`}?`, "Só rascunhos e notas reprovadas podem ser excluídos. O número da DPS não volta.", "Excluir", true))) return false;
    try {
      const r = await api.call(api.client.POST("/fiscal/nfse/excluir", { body: { ids } }));
      toast(contagem(r.afetadas, "excluída", "excluídas"));
      invalidar();
      return true;
    } catch (e) {
      falha(e, "Não foi possível excluir.");
      return false;
    }
  };

  const baixarXML = (id: string) => baixar(`/fiscal/nfse/${id}/xml`, { falha: "Não foi possível baixar o XML." });

  const imprimir = async (id: string) => {
    try {
      await abrirDANFSe(id);
    } catch (e) {
      falha(e, "Não foi possível abrir o DANFSe.");
    }
  };

  const abrirCancelamento = (id: string, numero: number) => {
    setMotivo("2");
    setJustificativa("");
    setCancelando({ id, numero });
  };
  const confirmarCancelamento = async () => {
    if (!cancelando) return;
    setEnviando(true);
    try {
      const n = await api.call(api.client.POST("/fiscal/nfse/{id}/cancelar", { params: { path: { id: cancelando.id } }, body: { motivo: Number(motivo) as 1, justificativa: justificativa.trim() } }));
      invalidar(cancelando.id);
      toast(`NFS-e nº ${n.numero} cancelada`);
      setCancelando(null);
    } catch (e) {
      falha(e, "Não foi possível cancelar agora.");
    } finally {
      setEnviando(false);
    }
  };

  const tam = justificativa.trim().length;
  const node = (
    <>
      {nodeConfirm}
      <EmailModal servico nota={emailando} padrao={emailando?.padrao} onClose={() => setEmailando(null)} onFeito={() => invalidar(emailando?.id)} />
      <Modal
        open={!!cancelando}
        onClose={() => setCancelando(null)}
        title={cancelando ? `Cancelar a NFS-e nº ${cancelando.numero}` : ""}
        footer={
          <>
            <button className="btn ghost" onClick={() => setCancelando(null)}>
              Voltar
            </button>
            <button className="btn danger" onClick={confirmarCancelamento} disabled={enviando || tam < 15 || tam > 255} data-testid="confirmar-cancelamento">
              {enviando ? "Cancelando…" : "Cancelar a NFS-e"}
            </button>
          </>
        }
      >
        <p className="muted" style={{ marginTop: 0 }}>
          O cancelamento é enviado à Sefin Nacional e não tem volta.
        </p>
        <div className="fgrid g2">
          <Field label="Motivo" req>
            <Select value={motivo} onChange={(e) => setMotivo(e.target.value)} options={MOTIVOS_CANCELAMENTO} aria-label="Motivo do cancelamento" />
          </Field>
          <Field label="Justificativa" req span={2} hint={`${tam}/255 · mínimo de 15 caracteres`}>
            <textarea rows={3} style={{ width: "100%" }} value={justificativa} maxLength={255} onChange={(e) => setJustificativa(e.target.value)} aria-label="Justificativa do cancelamento" />
          </Field>
        </div>
      </Modal>
    </>
  );

  const abrirEmail = (id: string, numero: number, padrao?: string) => setEmailando({ id, numero, padrao });

  return { abrirEmail, emitir, consultar, duplicar, excluir, baixarXML, baixando, imprimir, abrirCancelamento, node, invalidar, falha };
}
