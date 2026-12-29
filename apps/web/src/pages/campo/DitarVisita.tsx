import { Microphone, Stop } from "@phosphor-icons/react";
import { useState } from "react";
import type { Escopo } from "../../lib/offline/armazem";
import { useRede } from "../../lib/offline/rede";
import { useDitadoGuardado, useVisitaDitada, type RascunhoDitado } from "./visita-ditada";

/**
 * CRM-G08 · Visita ditada. O microfone do check-out: o vendedor fala e o formulário é PREENCHIDO para ele conferir; nada é gravado até o
 * toque em «Fazer check-out». Sem sinal, a fala fica na fila do campo e o rascunho aparece aqui quando o sinal volta. O que foi ouvido é
 * mostrado como texto: nunca vira comando.
 */
export function DitarVisita({ escopo, visitaId, clienteNome, onAplicar }: { escopo: Escopo | undefined; visitaId: string; clienteNome: string; onAplicar: (r: RascunhoDitado) => void }) {
  const rede = useRede();
  const [ultimo, setUltimo] = useState<RascunhoDitado | null>(null);
  const guardado = useDitadoGuardado(escopo, visitaId);
  const aplicar = (r: RascunhoDitado) => {
    onAplicar(r);
    setUltimo(r);
  };
  const d = useVisitaDitada({ escopo, visitaId, clienteNome, online: rede.online, aoRascunho: aplicar });
  const ouvindo = d.estado === "ouvindo";
  const entendendo = d.estado === "entendendo";
  const avisos = ultimo?.avisos ?? [];
  const usarGuardado = async () => {
    if (!guardado.pronto) return;
    aplicar(guardado.pronto);
    await guardado.dispensar(); // apaga do aparelho e tira o aviso «já foi entendida» da tela (o mesmo caminho do «Descartar»)
  };

  return (
    <section className="crm-ditar" aria-label="Ditar a visita" data-testid="crm-ditar">
      <button
        type="button"
        className={`btn crm-mic${ouvindo ? " ouvindo" : ""}`}
        aria-pressed={ouvindo}
        disabled={entendendo || !d.suportado}
        onClick={() => void (ouvindo ? d.parar() : d.iniciar())}
        data-testid="crm-ditar-mic"
      >
        {ouvindo ? <Stop className="ic" weight="fill" /> : <Microphone className="ic" />}
        <span>{entendendo ? "Interpretando o áudio…" : ouvindo ? "Toque para parar e preencher" : "Ditar a visita"}</span>
        {ouvindo && <i className="crm-mic-ponto" aria-hidden="true" />}
      </button>
      <span className="crm-dica">{d.suportado ? "Dite o resultado: «não comprou, estava com estoque, volta em 15 dias». Confira tudo antes de salvar." : "Este aparelho não grava áudio: preencha manualmente."}</span>
      {d.erro && <p className="crm-ditar-msg erro" role="alert" data-testid="crm-ditar-erro">{d.erro}</p>}
      {d.aviso && <p className="crm-ditar-msg" role="status" data-testid="crm-ditar-guardado">{d.aviso}</p>}
      {guardado.naFila && !d.aviso && <p className="crm-ditar-msg" role="status" data-testid="crm-ditar-na-fila">Áudio salvo neste aparelho: o preenchimento ocorre após a reconexão.</p>}
      {guardado.recusado && (
        <p className="crm-ditar-msg erro" role="alert" data-testid="crm-ditar-recusada">
          Não foi possível interpretar o áudio salvo: {guardado.recusado} <button type="button" className="btn sm" onClick={() => void guardado.dispensar()}>Descartar</button>
        </p>
      )}
      {guardado.pronto && (
        <div className="crm-ditar-msg" role="status" data-testid="crm-ditar-pronto">
          <p>O áudio gravado sem conexão já foi interpretado{guardado.pronto.texto ? <>: «{guardado.pronto.texto}»</> : "."}</p>
          <div className="crm-ditar-ac">
            <button type="button" className="btn primary sm" onClick={() => void usarGuardado()} data-testid="crm-ditar-usar">Preencher com o áudio</button>
            <button type="button" className="btn sm" onClick={() => void guardado.dispensar()} data-testid="crm-ditar-descartar">Descartar</button>
          </div>
        </div>
      )}
      {ultimo && (
        <div className="crm-ditar-msg conferir" role="status" data-testid="crm-ditar-conferir">
          <p><b>Preenchido pelo áudio. Confira antes de fazer o check-out.</b></p>
          {ultimo.texto && <p className="crm-ditar-ouvi" data-testid="crm-ditar-ouvi">Transcrição: «{ultimo.texto}»</p>}
          {avisos.length > 0 && (
            <ul data-testid="crm-ditar-avisos">
              {avisos.map((a) => <li key={a}>{a}</li>)}
            </ul>
          )}
        </div>
      )}
    </section>
  );
}
