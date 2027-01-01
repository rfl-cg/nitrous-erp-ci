// As cargas de entrega em aberto do aparelho (a mesma cópia local de «Entregas») no «Hoje» do celular (CEL-03). Só lê: quem
// atualiza a cópia é o motor do Modo vendedor (`lib/offline/motor.ts`) e a tela «Entregas».
import { useEffect, useState } from "react";
import type { Escopo } from "../../lib/offline/armazem";
import { aoMudarCargas, cargaAberta, cargasLocais } from "../../lib/offline/entregas";

/** `e` ausente (quem não entrega): 0, sem leitura nenhuma. */
export function useCargasAbertas(e: Escopo | undefined) {
  const [n, setN] = useState(0);
  const chave = e ? `${e.user_id}:${e.loja_id}` : "";
  useEffect(() => {
    if (!e) return;
    let vivo = true;
    const ler = () => void cargasLocais(e).then((l) => vivo && setN(l.filter(cargaAberta).length));
    ler();
    const solta = aoMudarCargas(ler);
    return () => {
      vivo = false;
      solta();
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps -- chave resume o escopo; o objeto e muda a cada render
  }, [chave]);
  return n;
}
