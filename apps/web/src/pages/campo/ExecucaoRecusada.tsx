// CAMPO-04: o envio de execução no ponto de venda que o sistema recusou. O vendedor lê o que respondeu e as fotos que tirou, no mesmo
// desenho do pedido «Para conferir»; a saída é descartar. Nada disto vai ao servidor.
import { Warning } from "@phosphor-icons/react";
import type { Schemas } from "@nitrous/api-client";
import type { ItemFila } from "../../lib/offline/fila";
import { Sheet } from "../../ui/ui";
import { fotosDaTentativa } from "./exec-local";
import { RespostasExec } from "./RespostasExec";
import "./crm-campo-f3.css";
import "./pedido.css";
import "./rascunhos.css";

/** O que o envio guarda só para mostrar (`enfileirarExecucao`); o enviado por uma versão anterior não tem `_vista`. */
export type CorpoRecusado = { _cliente_nome?: string; _campanha?: string; _vista?: Schemas["RespostaVista"][]; nota?: string };

export function ExecucaoRecusadaSheet({ fila, item, onDescartar, onFechar }: { fila: ItemFila[]; item: ItemFila; onDescartar: () => void; onFechar: () => void }) {
  const c = item.corpo as CorpoRecusado;
  const fotos = fotosDaTentativa(fila, item);
  return (
    <Sheet open onClose={onFechar} title={[c._cliente_nome, c._campanha].filter(Boolean).join(" · ") || "Execução no ponto de venda"}>
      <div className="cp-rasc-fl" data-testid="campo-execucao-recusada">
        <p className="cp-rasc-fl-top"><span className="cp-rasc-selo erro">Pendente de conferência</span></p>
        <section className="cp-pts" aria-label="Pontos para conferir">
          <h2><Warning className="ic" />1 ponto para conferir</h2>
          <ul><li>{item.erro ?? "O sistema recusou o envio."}</li></ul>
        </section>
        {c._vista && <RespostasExec respostas={c._vista} />}
        {c.nota && <p className="crm-nota">{c.nota}</p>}
        {fotos.length > 0 && (
          <div className="ex-fotos">
            {fotos.map((f) => <div className="ex-foto" key={f.id} data-testid="campo-recusa-foto"><img src={f.dataUrl} alt="Foto da gôndola" decoding="async" /></div>)}
          </div>
        )}
        <p className="cp-nota">Estes dados estão apenas neste aparelho e permanecem salvos até o descarte.</p>
        <div className="cp-rasc-ac">
          <button type="button" className="btn ghost danger" onClick={onDescartar}>Descartar</button>
        </div>
      </div>
    </Sheet>
  );
}
