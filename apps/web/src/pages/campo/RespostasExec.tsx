import type { Schemas } from "@nitrous/api-client";
import { brl } from "../../lib/format";
import "./crm-campo.css";

/** As respostas de uma execução no ponto de venda: no detalhe do supervisor e no envio que o sistema recusou ao vendedor. */
export function RespostasExec({ respostas }: { respostas: Schemas["RespostaVista"][] }) {
  return (
    <ul className="crm-itens">
      {respostas.map((r) => (
        <li key={r.item_id}><span><b>{r.texto}</b></span>
          {r.tipo === "presenca" ? <span className={`crm-pill ${r.presenca === "ausente" ? "d" : "ok"}`}>{r.presenca === "ausente" ? "Ausente" : "Presente"}</span> : r.tipo === "preco" ? <b className="num">{brl(r.valor_num ?? "0")}</b> : r.tipo === "numero" ? <b className="num">{r.valor_num}</b> : <b>{r.valor_texto === "sim" ? "Sim" : r.valor_texto === "nao" ? "Não" : r.valor_texto}</b>}
        </li>
      ))}
    </ul>
  );
}
