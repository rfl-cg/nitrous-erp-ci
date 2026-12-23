import type { Schemas } from "@nitrous/api-client";
import { brl, dataBR } from "../../lib/format";

export type CreditoLiberado = Schemas["CreditoPre"];

/**
 * PERM-16b: o crédito pré-autorizado que vale para o pedido em revisão (guardado nas regras do aparelho, então aparece sem sinal).
 * Aqui só se mostra: quem confere o saldo e usa o crédito é o servidor, quando o pedido chega.
 */
export function CreditoDoVendedor({ creditos, clienteId }: { creditos: CreditoLiberado[]; clienteId: string }) {
  const valem = creditos.filter((c) => !c.cliente_id || c.cliente_id === clienteId);
  if (!valem.length) return null;
  return (
    <section className="cp-lim cp-credito" aria-label="Crédito liberado" data-testid="campo-credito">
      <b>Crédito de desconto liberado para você</b>
      <ul>
        {valem.map((c) => (
          <li key={c.id}>
            <b>{brl(c.disponivel)}</b> acima do seu limite, até {dataBR(c.validade)}
            {c.cliente && ` · só ${c.cliente}`} · por {c.concedido_por || "quem aprova"}
            {c.impedimento && <small>{c.impedimento}</small>}
          </li>
        ))}
      </ul>
      <small>O sistema confere o saldo quando o pedido chega; o que passar vai para aprovação.</small>
    </section>
  );
}
