// Estado mínimo da abertura do recebimento no celular (CEL-11): mantido em arquivo próprio (~150 B) para `Compras.tsx`
// manter `ComprasListaCelular` montado durante rotação para paisagem (>= 768 px) sem puxar o restante de `recebimentoRegras`.
import { useSyncExternalStore } from "react";
import { criarArmazem } from "../../lib/store-externo";

const ativo = criarArmazem<boolean>(false);

export function marcarRecebimentoCelularAtivo(valor: boolean): void {
  ativo.definir(valor);
}

export function useRecebimentoCelularAtivo(): boolean {
  return useSyncExternalStore(
    (cb) => ativo.assinar(cb),
    () => ativo.obter(),
    () => false,
  );
}
