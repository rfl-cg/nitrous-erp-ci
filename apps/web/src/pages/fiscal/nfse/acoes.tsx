import { msgErroSimples } from "../../../lib/erro";
import { useQueryClient } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";
import { lazy, Suspense } from "react";
import { useAcaoUnicaDaTela, useEstadoDaTela } from "../../../lib/estado-da-tela";
import { api } from "../../../lib/session";
import { useModoUI } from "../../../shell/modo-ui";
import { Field, Modal, Select, useConfirm, useToast } from "../../../ui/ui";
import { useBaixarArquivo } from "../../../ui/useBaixarArquivo";
import { fraseAmbiente } from "../comum";
import { EmailModal } from "../EmailModal";
import { abrirDANFSe, MOTIVOS_CANCELAMENTO, MOTIVOS_SUBSTITUICAO, type NotaServico } from "./comum";
import { avisoPopupBloqueado, contagem } from "../../../lib/format";
import { abrirWhatsApp, linkWhatsApp } from "../../../lib/whatsapp";

const NfseAcoesFolhasCelular = lazy(() => import("../celular/NfseAcoesFolhasCelular"));

type CancEstado = { id: string; numero: number; ambiente?: number; motivo: string; justificativa: string; erro: string };
type SubstEstado = { id: string; numero: string | number; motivo: string; justificativa: string; erro: string };
type EmailAlvo = { id: string; numero: number; padrao?: string };

/** Emitir, consultar, cancelar, duplicar, excluir, XML e DANFSe: o mesmo comportamento na lista e na visualização. */
export function useAcoesNfse() {
  const qc = useQueryClient();
  const toast = useToast();
  const nav = useNavigate();
  const modo = useModoUI();
  const celular = modo === "celular";
  const { confirm, node: nodeConfirm } = useConfirm();
  const [cancelando, setCancelando] = useEstadoDaTela<CancEstado | null>("nfse-acoes:cancelar", null);
  const [emailando, setEmailando] = useEstadoDaTela<EmailAlvo | null>("nfse-acoes:email", null);
  const [substituindo, setSubstituindo] = useEstadoDaTela<SubstEstado | null>("nfse-acoes:substituir", null);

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
    else if (n.status === "enviando") toast(`NFS-e nº ${n.numero}: a Sefin ainda não respondeu. Use Consultar antes de enviar novamente.`, "erro");
    else toast(ok);
  };

  const { executar: executarEmitir, ocupado: emitindo } = useAcaoUnicaDaTela("nfse-acoes:emitir", async (id: string) => {
    try {
      const n = await api.call(api.client.POST("/fiscal/nfse/{id}/emitir", { params: { path: { id } } }));
      invalidar(id);
      resultado(n, `NFS-e nº ${n.numero} emitida`);
    } catch (e) {
      falha(e, "Não foi possível emitir agora.");
      invalidar(id);
    }
  });

  /** `substituta`: a emissão cancela a nota original, então pede confirmação em qualquer ambiente. No celular, toda emissão
   * confirma com guarda de 500 ms (fora da trava) e diz o `ambiente` da nota. */
  const emitir = async (id: string, numero: number, producao: boolean, substituta?: boolean, ambiente?: number) => {
    const noCelular = celular ? `${fraseAmbiente(ambiente)} ` : "";
    if (substituta) {
      const efeito = celular ? " A substituição não pode ser desfeita." : " O ambiente é de produção: a substituição não pode ser desfeita.";
      if (!(await confirm(`Emitir a nota substituta nº ${numero}?`, `${noCelular}Ao autorizar, a Sefin cancela a NFS-e original.${producao ? efeito : ""}`, "Emitir e substituir", false, "Cancelar", celular))) return null;
    } else if (producao || celular) {
      const msg = !producao ? "A nota será enviada para emissão na Sefin." : celular ? "A nota tem valor fiscal e só pode ser desfeita por cancelamento." : "O ambiente é de produção: a nota tem valor fiscal e só pode ser desfeita por cancelamento.";
      if (!(await confirm(`Emitir a NFS-e nº ${numero}?`, `${noCelular}${msg}`, "Emitir", false, "Cancelar", celular))) return null;
    }
    await executarEmitir(id);
    return null;
  };

  const { executar: executarConsultar, ocupado: consultando } = useAcaoUnicaDaTela("nfse-acoes:consultar", async (id: string) => {
    try {
      const n = await api.call(api.client.POST("/fiscal/nfse/{id}/consultar", { params: { path: { id } } }));
      invalidar(id);
      resultado(n, `Situação atualizada: ${n.status}`);
    } catch (e) {
      falha(e, "Não foi possível consultar agora.");
    }
  });
  /** A consulta pode mudar a situação da nota: no celular, pergunta antes e diz o `ambiente`. */
  const consultar = async (id: string, numero: number, ambiente?: number) => {
    if (celular && !(await confirm(`Consultar a NFS-e nº ${numero} na Sefin?`, `${fraseAmbiente(ambiente)} A situação da nota é atualizada com a resposta.`, "Consultar", false, "Cancelar", true))) return null;
    await executarConsultar(id);
    return null;
  };

  const { executar: duplicar } = useAcaoUnicaDaTela("nfse-acoes:duplicar", async (id: string) => {
    try {
      const n = await api.call(api.client.POST("/fiscal/nfse/{id}/duplicar", { params: { path: { id } } }));
      invalidar();
      toast(`Rascunho nº ${n.numero} criado`);
      void nav({ to: "/fiscal/nfse/$id/editar", params: { id: n.id } });
    } catch (e) {
      falha(e, "Não foi possível duplicar.");
    }
  });

  const excluir = async (ids: string[]) => {
    if (!(await confirm(`Excluir ${ids.length === 1 ? "o rascunho" : `${ids.length} rascunhos`}?`, "Apenas rascunhos e notas reprovadas podem ser excluídos. O número da DPS não é reaproveitado.", "Excluir", true, "Cancelar", celular))) return false;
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

  /** Abre o WhatsApp com o link do DANFSe; quem envia é a pessoa. */
  const enviarWhatsApp = async (id: string) => {
    try {
      const n = await api.call(api.client.GET("/fiscal/nfse/{id}", { params: { path: { id } } }));
      const r = await api.call(api.client.POST("/fiscal/nfse/{id}/link/envio", { params: { path: { id } } }));
      qc.invalidateQueries({ queryKey: ["link-publico", "nfse", id] });
      qc.invalidateQueries({ queryKey: ["nfse-eventos"] });
      abrirWhatsApp(linkWhatsApp(n.tomador?.telefone, `NFS-e nº ${n.numero_nfse || n.numero}: ${r.link}`), avisoPopupBloqueado(toast));
    } catch (e) {
      falha(e, "Não foi possível preparar o envio.");
    }
  };

  const abrirSubstituicao = (id: string, numero: string | number) => {
    setSubstituindo({ id, numero, motivo: "", justificativa: "", erro: "" });
  };
  const fecharSubstituicao = () => setSubstituindo(null);
  const { executar: confirmarSubstituicao, ocupado: enviandoSubst } = useAcaoUnicaDaTela("nfse-acoes:substituir", async () => {
    if (!substituindo) return;
    setSubstituindo((a) => (a ? { ...a, erro: "" } : a));
    try {
      const n = await api.call(api.client.POST("/fiscal/nfse/{id}/substituir", { params: { path: { id: substituindo.id } }, body: { motivo: substituindo.motivo as "99", justificativa: substituindo.justificativa.trim() || undefined } }));
      invalidar(substituindo.id);
      setSubstituindo(null);
      toast(`Rascunho da substituta nº ${n.numero} criado. Confira e emita.`);
      void nav({ to: "/fiscal/nfse/$id/editar", params: { id: n.id } });
    } catch (e) {
      const m = msgErroSimples(e, "Não foi possível substituir.");
      setSubstituindo((a) => (a ? { ...a, erro: m } : a));
      toast(m, "erro");
    }
  });

  const abrirCancelamento = (id: string, numero: number, ambiente?: number) => {
    setCancelando({ id, numero, ambiente, motivo: "2", justificativa: "", erro: "" });
  };
  const fecharCancelamento = () => setCancelando(null);
  const { executar: confirmarCancelamento, ocupado: enviandoCanc } = useAcaoUnicaDaTela("nfse-acoes:cancelar", async () => {
    if (!cancelando) return;
    setCancelando((a) => (a ? { ...a, erro: "" } : a));
    try {
      const n = await api.call(api.client.POST("/fiscal/nfse/{id}/cancelar", { params: { path: { id: cancelando.id } }, body: { motivo: Number(cancelando.motivo) as 1, justificativa: cancelando.justificativa.trim() } }));
      invalidar(cancelando.id);
      toast(`NFS-e nº ${n.numero} cancelada`);
      setCancelando(null);
    } catch (e) {
      const m = msgErroSimples(e, "Não foi possível cancelar agora.");
      setCancelando((a) => (a ? { ...a, erro: m } : a));
      toast(m, "erro");
    }
  });

  const abrirEmail = (id: string, numero: number, padrao?: string) => setEmailando({ id, numero, padrao });
  const fecharEmail = () => setEmailando(null);

  const motivo = cancelando?.motivo ?? "2";
  const justificativa = cancelando?.justificativa ?? "";
  const tam = justificativa.trim().length;
  const motivoSubst = substituindo?.motivo ?? "";
  const justificativaSubst = substituindo?.justificativa ?? "";
  const tamSubst = justificativaSubst.trim().length;
  const substOk = motivoSubst !== "" && tamSubst <= 255 && (tamSubst >= 15 || (tamSubst === 0 && motivoSubst !== "99"));

  const node = (
    <>
      {nodeConfirm}
      {celular ? (
        (cancelando || substituindo || emailando) && (
          <Suspense fallback={null}>
            <NfseAcoesFolhasCelular
              cancelando={cancelando}
              motivo={motivo}
              setMotivo={(v) => setCancelando((a) => (a ? { ...a, motivo: v } : a))}
              justificativa={justificativa}
              setJustificativa={(v) => setCancelando((a) => (a ? { ...a, justificativa: v } : a))}
              erroCanc={cancelando?.erro ?? ""}
              fecharCancelamento={fecharCancelamento}
              confirmarCancelamento={confirmarCancelamento}
              enviandoCanc={enviandoCanc}
              substituindo={substituindo}
              motivoSubst={motivoSubst}
              setMotivoSubst={(v) => setSubstituindo((a) => (a ? { ...a, motivo: v } : a))}
              justificativaSubst={justificativaSubst}
              setJustificativaSubst={(v) => setSubstituindo((a) => (a ? { ...a, justificativa: v } : a))}
              erroSubst={substituindo?.erro ?? ""}
              fecharSubstituicao={fecharSubstituicao}
              confirmarSubstituicao={confirmarSubstituicao}
              enviandoSubst={enviandoSubst}
              emailando={emailando}
              fecharEmail={fecharEmail}
              onEmailFeito={(id) => invalidar(id)}
            />
          </Suspense>
        )
      ) : (
        <>
          <Modal
            open={!!substituindo}
            onClose={fecharSubstituicao}
            title={substituindo ? `Substituir a NFS-e nº ${substituindo.numero}` : ""}
            footer={
              <>
                <button className="btn ghost" onClick={fecharSubstituicao}>
                  Voltar
                </button>
                <button className="btn primary" onClick={() => void confirmarSubstituicao()} disabled={enviandoSubst || !substOk} data-testid="confirmar-substituicao">
                  {enviandoSubst ? "Criando…" : "Criar a substituta"}
                </button>
              </>
            }
          >
            <p className="muted" style={{ marginTop: 0 }}>
              Um rascunho é criado com os dados desta nota. Corrija e emita: ao autorizar a nova, a Sefin cancela esta. Nada é enviado agora.
            </p>
            <p className="muted" data-testid="substituicao-mes">
              Nos relatórios e no fechamento, esta nota é removida das somas do mês de emissão e a substituta é incluída no mês da nova emissão, com a mesma competência.
            </p>
            <div className="fgrid g2">
              <Field label="Motivo" req span={2}>
                <Select value={motivoSubst} onChange={(e) => setSubstituindo((a) => (a ? { ...a, motivo: e.target.value } : a))} placeholder="Selecione" options={MOTIVOS_SUBSTITUICAO} aria-label="Motivo da substituição" data-testid="motivo-substituicao" />
              </Field>
              <Field label="Justificativa" req={motivoSubst === "99"} span={2} hint={`${tamSubst}/255 · ${motivoSubst === "99" ? "mínimo de 15 caracteres" : "opcional; se preencher, mínimo de 15"}`}>
                <textarea rows={3} style={{ width: "100%" }} value={justificativaSubst} maxLength={255} onChange={(e) => setSubstituindo((a) => (a ? { ...a, justificativa: e.target.value } : a))} aria-label="Justificativa da substituição" />
              </Field>
            </div>
          </Modal>
          <EmailModal servico nota={emailando} padrao={emailando?.padrao} onClose={fecharEmail} onFeito={() => invalidar(emailando?.id)} />
          <Modal
            open={!!cancelando}
            onClose={fecharCancelamento}
            title={cancelando ? `Cancelar a NFS-e nº ${cancelando.numero}` : ""}
            footer={
              <>
                <button className="btn ghost" onClick={fecharCancelamento}>
                  Voltar
                </button>
                <button className="btn danger" onClick={() => void confirmarCancelamento()} disabled={enviandoCanc || tam < 15 || tam > 255} data-testid="confirmar-cancelamento">
                  {enviandoCanc ? "Cancelando…" : "Cancelar a NFS-e"}
                </button>
              </>
            }
          >
            <p className="muted" style={{ marginTop: 0 }}>
              O cancelamento é enviado à Sefin Nacional e não pode ser desfeito.
            </p>
            <div className="fgrid g2">
              <Field label="Motivo" req>
                <Select value={motivo} onChange={(e) => setCancelando((a) => (a ? { ...a, motivo: e.target.value } : a))} options={MOTIVOS_CANCELAMENTO} aria-label="Motivo do cancelamento" />
              </Field>
              <Field label="Justificativa" req span={2} hint={`${tam}/255 · mínimo de 15 caracteres`}>
                <textarea rows={3} style={{ width: "100%" }} value={justificativa} maxLength={255} onChange={(e) => setCancelando((a) => (a ? { ...a, justificativa: e.target.value } : a))} aria-label="Justificativa do cancelamento" />
              </Field>
            </div>
          </Modal>
        </>
      )}
    </>
  );

  return {
    abrirEmail, enviarWhatsApp, abrirSubstituicao, emitir, emitindo, consultar, consultando,
    duplicar, excluir, baixarXML, baixando, imprimir, abrirCancelamento, node, invalidar, falha,
  };
}
