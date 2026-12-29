// CEL-05: mantém o desconto do cupom em dia com o pedido em andamento, pelo mesmo cálculo do formulário completo
// (`usePromocoesPedido`, `POST /promocoes/simular`). Sem tela: grava no rascunho o que o sistema respondeu, e o total, as
// parcelas e a fila leem de lá.
import { useEffect } from "react";
import { hojeISO } from "../../../lib/datas";
import { useRede } from "../../../lib/offline/rede";
import { useMe } from "../../../lib/session";
import { usePromocoesPedido } from "../../vendas/promocoes";
import { useCarrinho } from "../carrinho";
import { baseDoCupom } from "../passos";

const FALHA = "Não foi possível conferir o cupom agora; o total será confirmado no envio.";

function Calculo() {
  const c = useCarrinho();
  const me = useMe().data;
  const r = c.rascunho!;
  const cliente = r.cliente && !r.cliente.provisorio ? r.cliente.id : undefined;
  const p = usePromocoesPedido({ linhas: r.linhas, data: r.data_envio ?? hojeISO(), cliente, loja: me?.loja_atual.id, cupom: r.cupom ?? "" });
  const base = baseDoCupom(r);
  useEffect(() => {
    // a falha não apaga o desconto que já tinha sido calculado para este mesmo pedido
    if (!p.calculado && !(p.falhou && r.cupom_calculo?.base !== base)) return;
    const erro = p.calculado ? p.cupomErro : FALHA;
    const calculo = { base, desconto: p.calculado ? p.totalCupom : 0, ...(erro ? { erro } : {}) };
    if (JSON.stringify(calculo) !== JSON.stringify(r.cupom_calculo)) c.definirCupomCalculo(calculo);
  });
  return null;
}

export default function SincronizaCupom() {
  const c = useCarrinho();
  const online = useRede().online;
  const r = c.rascunho;
  // trocar de cliente refaz o cálculo: as regras de preço podem ser outras
  return online && r?.cupom && r.linhas.length ? <Calculo key={r.cliente?.id ?? ""} /> : null;
}
