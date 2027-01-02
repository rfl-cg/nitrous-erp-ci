// Peças compartilhadas das telas de celular do pacote CEL-14B (Boletos, Remessa, Retorno, Fluxo de caixa, DRE e Orçamento).
import { brl } from "../../../lib/format";
import { numeroCasas } from "../../../lib/numeros";
import { SemConexao } from "../../../ui/celular/Estados";
import type { Tom } from "../../../ui/celular/Linha";
import { Button } from "../../../ui/ui";
import "./fin-cel-14b.css";

/** Estado «Sem conexão» com botão «Tentar novamente» para consultas pausadas sem rede. */
export function EstadoSemConexao14b({ aoTentar }: { aoTentar: () => void }) {
  return (
    <div className="fin14-stack">
      <SemConexao />
      <Button className="cel-bt largo" onClick={aoTentar}>
        Tentar novamente
      </Button>
    </div>
  );
}

/** Valor monetário com sinal tipográfico de menos («− R$ 1.234,56» ou «R$ 1.234,56»). */
export function brlSinal(valor: string | number | null | undefined, mostrarMais = false): string {
  const n = Number(valor ?? 0);
  if (!Number.isFinite(n)) return brl(0);
  if (n < 0) return `− ${brl(-n)}`;
  if (mostrarMais && n > 0) return `+ ${brl(n)}`;
  return brl(n);
}

/** Percentual formatado com 1 casa («11,3 %»), sem sinal duplicado. */
export function pctFormatado(valor: number, casas = 1): string {
  if (!Number.isFinite(valor)) return "—";
  const sinal = valor < 0 ? "−" : "";
  return `${sinal}${numeroCasas(Math.abs(valor), casas)} %`;
}

/** Mapeia cor de situação do financeiro para o tom semântico de `Linha`. */
export function tomDaCor(cor?: string): Tom {
  switch (cor) {
    case "verde":
      return "sucesso";
    case "vermelho":
      return "perigo";
    case "laranja":
    case "amarelo":
      return "aviso";
    case "azul":
      return "info";
    default:
      return "neutro";
  }
}

/** Proporção segura [0..1] para barras de progresso via `scaleX`. */
export function proporcao(parte: number, total: number): number {
  if (total <= 0 || !Number.isFinite(parte)) return 0;
  return Math.max(0, Math.min(1, Math.abs(parte) / total));
}
