import { useDock, LADOS, MODOS, PADRAO, ROTULO_LADO } from "./dock-pref";

/** Conteúdo da opção do dock no topo (RV-04): chunk à parte, baixado quando o navegador fica ocioso. */
export default function DockOpcoesConteudo({ close }: { close: () => void }) {
  const { modo, posicao, lado, aplicar, voltarAoPadrao } = useDock();
  const padrao = modo === PADRAO.modo && posicao === PADRAO.posicao;
  return (
    <>
      <div className="h">Posição do dock</div>
      <div className="seg dock-seg" role="group" aria-label="Posição do dock">
        {LADOS.map((z) => (
          <button key={z} type="button" aria-pressed={lado === z} onClick={() => aplicar({ modo: "fixo", posicao: z })}>
            {ROTULO_LADO[z]}
          </button>
        ))}
      </div>
      <div className="h">Comportamento</div>
      <div className="seg dock-seg" role="group" aria-label="Comportamento do dock">
        {MODOS.map(([m, rotulo]) => (
          <button key={m} type="button" aria-pressed={modo === m} onClick={() => aplicar({ modo: m, posicao })}>
            {rotulo}
          </button>
        ))}
      </div>
      <p className="dock-cfg-nota">Fica salvo na sua conta, em todos os aparelhos. No modo fixo, dá para arrastar o dock pela alça ou movê-lo com as setas, com a alça em foco.</p>
      {!padrao && (
        <>
          <div className="sep" />
          <button type="button" className="it" onClick={() => (voltarAoPadrao(), close())}>
            Voltar ao padrão
          </button>
        </>
      )}
    </>
  );
}
