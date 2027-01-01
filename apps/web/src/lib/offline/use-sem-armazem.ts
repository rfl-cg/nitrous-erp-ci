// ROB-109: «este aparelho não guarda dados» (sem IndexedDB) num gancho só, para o cabeçalho do campo (`Layout`) e a tela do pedido
// (`CampoPedido`) lerem a mesma resposta. `null` enquanto o aparelho ainda responde; o `aparelhoSemArmazem` guarda a abertura do banco, então a pergunta é barata.
import { useEffect, useState } from "react";
import { aparelhoSemArmazem } from "./armazem";

export function useSemArmazem(): boolean | null {
  const [sem, setSem] = useState<boolean | null>(null);
  useEffect(() => {
    let vivo = true;
    void aparelhoSemArmazem().then((v) => vivo && setSem(v));
    return () => {
      vivo = false;
    };
  }, []);
  return sem;
}
