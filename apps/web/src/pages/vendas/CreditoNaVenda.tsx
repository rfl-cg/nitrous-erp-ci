import type { Schemas } from "@nitrous/api-client";
import { useQuery } from "@tanstack/react-query";
import { useDebouncedValor } from "../../lib/debounce";
import { brl } from "../../lib/format";
import { api } from "../../lib/session";
import { CreditoDoVendedor, type CreditoLiberado } from "../campo/Credito";
import "../campo/pedido.css";

/**
 * PERM-16b no formulário do computador: o mesmo quadro de crédito do app do vendedor e, num documento novo, quanto este
 * documento usaria. Quem calcula é o servidor, pela mesma gravação do «Salvar» (desfeita no fim); `corpo` nulo não confere
 * (edição, código de gerente digitado ou sem permissão). Sem crédito liberado nada aparece.
 */
export function CreditoNaVenda({ etapa, creditos, clienteId, corpo }: { etapa: "orcamento" | "venda"; creditos: CreditoLiberado[]; clienteId: string; corpo: Schemas["PedidoInput"] | null }) {
  const texto = useDebouncedValor(corpo ? JSON.stringify(corpo) : "", 600);
  const conferido = useQuery({
    queryKey: ["campo", "conferir", etapa, texto],
    enabled: !!texto,
    retry: false,
    gcTime: 0,
    queryFn: () => api.call(api.client.POST("/campo/conferir", { params: { query: { etapa } }, body: JSON.parse(texto) as Schemas["PedidoInput"] })),
  });
  // recusa de regra aparece ao salvar; aqui, com erro, só some a previsão do uso
  const usa = Number((texto && !conferido.isError && conferido.data?.credito_usado) || 0);
  const valem = creditos.filter((c) => (!c.cliente_id || c.cliente_id === clienteId) && !c.impedimento);
  const sobra = Math.max(valem.reduce((s, c) => s + Number(c.disponivel), 0) - usa, 0);
  return (
    <CreditoDoVendedor creditos={creditos} clienteId={clienteId} rodape="O sistema confere o saldo novamente ao salvar.">
      {usa > 0 && (
        <p role="status" data-testid="credito-na-venda">
          {etapa === "venda" ? "Esta venda" : "Este orçamento"} usa <b>{brl(usa)}</b> do seu crédito pré-autorizado; restam <b>{brl(sobra)}</b>.
        </p>
      )}
    </CreditoDoVendedor>
  );
}
