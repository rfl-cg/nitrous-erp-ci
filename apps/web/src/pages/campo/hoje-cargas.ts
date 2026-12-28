// As cargas de entrega em aberto do aparelho (a mesma cópia local de «Entregas»): «Hoje» e o Início do celular (CEL-03).
import { useEffect, useState } from "react";
import type { Escopo } from "../../lib/offline/armazem";
import { aoMudarCargas, cargaAberta, cargasLocais, sincronizarEntregas } from "../../lib/offline/entregas";
import { useRede } from "../../lib/offline/rede";

/** `e` ausente (quem não entrega): 0, sem leitura nenhuma. */
export function useCargasAbertas(e: Escopo | undefined) {
  const [n, setN] = useState(0);
  const online = useRede().online;
  const chave = e ? `${e.user_id}:${e.loja_id}` : "";
  useEffect(() => {
    if (!e) return;
    let vivo = true;
    const ler = () => void cargasLocais(e).then((l) => vivo && setN(l.filter(cargaAberta).length));
    ler();
    // melhor-esforço: sem atualizar, o número é o das cargas guardadas
    if (online) void sincronizarEntregas(e).catch(() => undefined);
    const solta = aoMudarCargas(ler);
    return () => {
      vivo = false;
      solta();
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps -- chave resume o escopo; o objeto e muda a cada render
  }, [chave, online]);
  return n;
}
