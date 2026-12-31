import { ApiError, ehProblema } from "@nitrous/api-client";
import { useEffect, useRef, useState } from "react";
import { flushSync } from "react-dom";
import { imprimirPagina } from "../lib/documentos";
import { msgErro } from "../lib/erro";
import { api } from "../lib/session";
import { Field, Modal, Textarea, useToast } from "./ui";
import { useBaixarArquivo, type OpcoesBaixar } from "./useBaixarArquivo";
import { MarcaImpressao } from "./MarcaImpressao";

// PERM-18: exportação com motivo e com aprovação. Quando a empresa exige, a API responde 422 (falta o motivo) ou 409 aprovacao_necessaria
// (precisa da aprovação de outra pessoa, presa àquele conteúdo e usada uma vez). Em vez de um erro sem saída, abre este pedido: o motivo,
// «Pedir aprovação» e, depois, «Baixar» de novo. Quem decide é outra pessoa, na Caixa de aprovações.
// PRINT-02: imprimir pela tela passa pelo mesmo pedido (`imprimir`) e recebe de volta a identificação que a folha leva.

type Pedido = { caminho: string; opcoes: OpcoesBaixar; pedir?: string; exigeAprovacao: boolean; impressao?: boolean };

export function useExportacao() {
  const base = useBaixarArquivo();
  const toast = useToast();
  const [pend, setPend] = useState<Pedido | null>(null);
  const [motivo, setMotivo] = useState("");
  const [enviado, setEnviado] = useState(false);
  const [ocupado, setOcupado] = useState(false);
  const [origem, setOrigem] = useState<string | null>(null);
  const imprimindo = useRef(false);

  // A autorização vale para a impressão pedida: o próximo toque ou tecla na tela (inclusive o Ctrl+P) já pede outra.
  useEffect(() => {
    if (origem === null) return;
    const limpar = () => setOrigem(null);
    window.addEventListener("pointerdown", limpar, true);
    window.addEventListener("keydown", limpar, true);
    return () => {
      window.removeEventListener("pointerdown", limpar, true);
      window.removeEventListener("keydown", limpar, true);
    };
  }, [origem]);

  /** `caminho`: a rota que autoriza a impressão (GET; POST quando há `corpo`). `pedir`: a mesma da exportação. */
  const imprimir = async (caminho: string, { corpo, pedir, motivo: m }: { corpo?: unknown; pedir: string; motivo?: string }) => {
    if (imprimindo.current) return;
    imprimindo.current = true;
    try {
      const res = await api.fetch(new Request("/v1" + caminho, {
        method: corpo ? "POST" : "GET",
        headers: { ...(corpo ? { "Content-Type": "application/json" } : {}), ...(m ? { "X-Motivo-Exportacao": "utf8:" + encodeURIComponent(m) } : {}) },
        body: corpo ? JSON.stringify(corpo) : undefined,
      }));
      if (!res.ok) throw await ApiError.daResposta(res);
      const { origem: o } = (await res.json()) as { origem: string };
      // a folha precisa estar pronta na tela antes de o navegador abrir a impressão
      flushSync(() => setOrigem(o));
      imprimirPagina();
    } catch (e) {
      const exigeAprovacao = ehProblema(e, "aprovacao_necessaria");
      if (exigeAprovacao || ehProblema(e, "motivo_exportacao")) {
        setMotivo(m ?? "");
        setPend({ caminho, opcoes: { corpo, falha: "" }, pedir, exigeAprovacao, impressao: true });
      } else toast(msgErro(e, "Não foi possível imprimir."), "erro");
    } finally {
      imprimindo.current = false;
    }
  };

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
    if (p.impressao) void imprimir(p.caminho, { corpo: p.opcoes.corpo, pedir: p.pedir!, motivo: m });
    else void baixar(p.caminho, p.opcoes, { pedir: p.pedir, motivo: m });
  };
  const node = (
    <Modal
      open={!!pend}
      onClose={fechar}
      title={pend?.exigeAprovacao ? `Esta ${pend.impressao ? "impressão" : "exportação"} precisa de aprovação` : `Informe o motivo da ${pend?.impressao ? "impressão" : "exportação"}`}
      footer={
        <>
          <button className="btn ghost" onClick={fechar}>
            Cancelar
          </button>
          {pend?.exigeAprovacao && !enviado && (
            <button className="btn" onClick={pedirAprovacao} disabled={ocupado || !motivo.trim()} data-testid="exportacao-pedir">
              Solicitar aprovação
            </button>
          )}
          <button className="btn primary" onClick={baixarAgora} disabled={ocupado || !motivo.trim()} data-testid="exportacao-baixar">
            {`${pend?.impressao ? "Imprimir" : "Baixar"}${pend?.exigeAprovacao ? " (já aprovada)" : ""}`}
          </button>
        </>
      }
    >
      <p className="muted">
        {pend?.exigeAprovacao
          ? "Esta lista excede o limite liberado pela empresa sem aprovação. Informe o motivo e solicite a aprovação de outra pessoa; ela é válida para este conteúdo, uma única vez."
          : `A empresa exige o motivo para ${pend?.impressao ? "imprimir" : "exportar"} uma lista deste tamanho. O motivo fica registrado no histórico.`}
      </p>
      <Field label="Motivo">
        <Textarea value={motivo} maxLength={300} onChange={(e) => setMotivo(e.target.value)} aria-label={`Motivo da ${pend?.impressao ? "impressão" : "exportação"}`} />
      </Field>
      {enviado && (
        <p role="status" data-testid="exportacao-aguardando">
          Pedido enviado. Assim que outra pessoa aprovar, volte aqui e toque em «{pend?.impressao ? "Imprimir" : "Baixar"} (já aprovada)».
        </p>
      )}
    </Modal>
  );
  const marca = (controlada?: boolean) => <MarcaImpressao controlada={controlada} origem={origem} />;
  return { baixar, baixando: base.baixando, node, imprimir, marca };
}
