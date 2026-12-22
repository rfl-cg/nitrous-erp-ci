import { ApiError, ehProblema } from "@nitrous/api-client";
import { useState } from "react";
import { msgErro } from "../lib/erro";
import { api } from "../lib/session";
import { Field, Modal, Textarea, useToast } from "./ui";
import { useBaixarArquivo, type OpcoesBaixar } from "./useBaixarArquivo";

// PERM-18: exportação com motivo e com aprovação. Quando a empresa exige, a API responde 422 (falta o motivo) ou 409 aprovacao_necessaria
// (precisa da aprovação de outra pessoa, presa àquele conteúdo e usada uma vez). Em vez de um erro sem saída, abre este pedido: o motivo,
// «Pedir aprovação» e, depois, «Baixar» de novo. Quem decide é outra pessoa, na Caixa de aprovações.

type Pedido = { caminho: string; opcoes: OpcoesBaixar; pedir?: string; exigeAprovacao: boolean };

export function useExportacao() {
  const base = useBaixarArquivo();
  const toast = useToast();
  const [pend, setPend] = useState<Pedido | null>(null);
  const [motivo, setMotivo] = useState("");
  const [enviado, setEnviado] = useState(false);
  const [ocupado, setOcupado] = useState(false);

  /** `pedir`: caminho do POST que só solicita a aprovação (por padrão, `/exportar` vira `/exportar/aprovacao`). */
  const baixar = (caminho: string, opcoes: OpcoesBaixar, { pedir, motivo: m }: { pedir?: string; motivo?: string } = {}) =>
    base.baixar(caminho, {
      ...opcoes,
      cabecalhos: m ? { ...opcoes.cabecalhos, "X-Motivo-Exportacao": "utf8:" + encodeURIComponent(m) } : opcoes.cabecalhos,
      aoFalhar: (e) => {
        const exigeAprovacao = ehProblema(e, "aprovacao_necessaria");
        if (!exigeAprovacao && !ehProblema(e, "motivo_exportacao")) return;
        setMotivo(m ?? "");
        setPend({ caminho, opcoes, pedir, exigeAprovacao });
      },
    });
  const fechar = () => {
    setPend(null);
    setMotivo("");
    setEnviado(false);
  };
  const caminhoPedir = (p: Pedido) => p.pedir ?? p.caminho.replace(/\/exportar(?=\?|$)/, p.caminho.startsWith("/relatorios/") ? "/aprovacao" : "/exportar/aprovacao");
  const pedirAprovacao = async () => {
    if (!pend) return;
    setOcupado(true);
    try {
      const res = await api.fetch(new Request("/v1" + caminhoPedir(pend), { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ motivo: motivo.trim(), receita: pend.opcoes.corpo }) }));
      if (!res.ok) throw await ApiError.daResposta(res);
      setEnviado(true);
    } catch (e) {
      toast(msgErro(e, "Não foi possível pedir a aprovação."), "erro");
    } finally {
      setOcupado(false);
    }
  };
  const baixarAgora = () => {
    if (!pend) return;
    const p = pend;
    const m = motivo.trim();
    fechar();
    void baixar(p.caminho, p.opcoes, { pedir: p.pedir, motivo: m });
  };
  const node = (
    <Modal
      open={!!pend}
      onClose={fechar}
      title={pend?.exigeAprovacao ? "Esta exportação precisa de aprovação" : "Informe o motivo da exportação"}
      footer={
        <>
          <button className="btn ghost" onClick={fechar}>
            Cancelar
          </button>
          {pend?.exigeAprovacao && !enviado && (
            <button className="btn" onClick={pedirAprovacao} disabled={ocupado || !motivo.trim()} data-testid="exportacao-pedir">
              Pedir aprovação
            </button>
          )}
          <button className="btn primary" onClick={baixarAgora} disabled={ocupado || !motivo.trim()} data-testid="exportacao-baixar">
            {pend?.exigeAprovacao ? "Baixar (já aprovada)" : "Baixar"}
          </button>
        </>
      }
    >
      <p className="muted">
        {pend?.exigeAprovacao
          ? "Esta lista passa do limite que a empresa libera sem aprovação. Diga o motivo e peça a aprovação de outra pessoa; ela vale para este conteúdo, uma única vez."
          : "A empresa pede o motivo para exportar uma lista deste tamanho. Ele fica no histórico."}
      </p>
      <Field label="Motivo">
        <Textarea value={motivo} maxLength={300} onChange={(e) => setMotivo(e.target.value)} aria-label="Motivo da exportação" />
      </Field>
      {enviado && (
        <p role="status" data-testid="exportacao-aguardando">
          Pedido enviado. Assim que outra pessoa aprovar, volte aqui e toque em «Baixar (já aprovada)».
        </p>
      )}
    </Modal>
  );
  return { baixar, baixando: base.baixando, node };
}
