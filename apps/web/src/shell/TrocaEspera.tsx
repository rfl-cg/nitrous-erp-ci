// TROCA-LOJA-62: o que aparece no lugar do conteúdo enquanto a loja (ou empresa) nova não responde. Passados 10 s, explica e
// oferece tentar de novo ou recarregar; o conteúdo anterior continua escondido e montado.
import { useQueryClient } from "@tanstack/react-query";
import { useEffect, useRef } from "react";
import { dispensarAvisoDoNavegador, TEXTO_SEM_SALVAR, TITULO_SEM_SALVAR } from "../lib/saida-segura";
import { useArmazem } from "../lib/store-externo";
import { historicoAssentado } from "../ui/layers";
import { useConfirm } from "../ui/ui";
import { digitouAqui, espera, tentarDeNovo } from "./troca";

export function TrocaEspera() {
  const estado = useArmazem(espera);
  const qc = useQueryClient();
  const { confirm, node } = useConfirm();
  const caixa = useRef<HTMLDivElement>(null);
  const demorou = !!estado?.demorou;
  // o foco vai para a explicação só se estava perdido: quem está no menu ou no topo continua lá
  useEffect(() => {
    if (demorou && (!document.activeElement || document.activeElement === document.body)) caixa.current?.focus({ preventScroll: true });
  }, [demorou]);
  const oQue = estado?.alvo === "empresa" ? "empresa" : "loja";

  const tentar = () => {
    caixa.current?.focus({ preventScroll: true });
    void tentarDeNovo(qc);
  };
  const recarregar = async () => {
    // a pergunta é sempre a do sistema: o Safari do iPhone e do iPad não mostra a do navegador. Há o que perder quando a guarda
    // do formulário (useSaidaSegura) recusaria sair ou, nas telas sem ela, quando a pessoa digitou algo aqui
    const saida = new Event("beforeunload", { cancelable: true });
    window.dispatchEvent(saida);
    if (saida.defaultPrevented || digitouAqui()) {
      if (!(await confirm(TITULO_SEM_SALVAR, TEXTO_SEM_SALVAR, "Recarregar sem salvar", true, "Continuar esperando"))) return;
      await historicoAssentado(); // no toque a pergunta é uma folha com entrada no histórico: ela sai antes de recarregar
      dispensarAvisoDoNavegador();
    }
    window.location.reload();
  };

  return (
    <>
      <div ref={caixa} tabIndex={-1} className={`troca-espera${demorou ? " demorou" : ""}`} data-testid="troca-espera">
        <p role="status">
          {estado && (demorou
            ? <><b>A {oQue} ainda não respondeu.</b>O conteúdo anterior fica escondido até ela responder. O que você digitou continua aqui.</>
            : `Carregando a ${oQue}…`)}
        </p>
        {demorou && (
          <div className="troca-espera-acoes">
            <button type="button" className="btn primary" onClick={tentar}>Tentar de novo</button>
            <button type="button" className="btn" onClick={() => void recarregar()}>Recarregar</button>
          </div>
        )}
      </div>
      {node}
    </>
  );
}
