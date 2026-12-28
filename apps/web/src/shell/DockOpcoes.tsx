import { useDock, LADOS, MODOS, PADRAO, ROTULO_LADO } from "./dock-pref";

/** Conteúdo da opção do dock no topo (RV-04): chunk à parte, baixado quando o navegador fica ocioso. */
export default function DockOpcoesConteudo({ close }: { close: () => void }) {
  const { modo, posicao, lado, nomes, escolha, atual, aplicar, rotular, voltarAoPadrao } = useDock();
  const padrao = modo === PADRAO.modo && posicao === PADRAO.posicao && !escolha;
  return (
    <>
      <div className="h">Posição do dock</div>
      <div className="seg dock-seg" role="group" aria-label="Posição do dock">
        {LADOS.map((z) => (
          <button key={z} type="button" aria-pressed={lado === z} onClick={() => aplicar({ ...atual, modo: "fixo", posicao: z })}>
            {ROTULO_LADO[z]}
          </button>
        ))}
      </div>
      <div className="h">Comportamento</div>
      <div className="seg dock-seg" role="group" aria-label="Comportamento do dock">
        {MODOS.map(([m, rotulo]) => (
          <button key={m} type="button" aria-pressed={modo === m} onClick={() => aplicar({ ...atual, modo: m, posicao })}>
            {rotulo}
          </button>
        ))}
      </div>
      {lado !== "embaixo" && (
        <>
          <div className="h">Menu</div>
          <div className="seg dock-seg dois" role="group" aria-label="Nomes no menu">
            <button type="button" aria-pressed={!nomes} onClick={() => rotular("icones")}>
              Só ícones
            </button>
            <button type="button" aria-pressed={nomes} onClick={() => rotular("nomes")}>
              Com nomes
            </button>
          </div>
        </>
      )}
      <p className="dock-cfg-nota">A preferência é salva na sua conta, em todos os aparelhos. No modo fixo, é possível arrastar o dock pela alça ou movê-lo com as setas, com a alça em foco.</p>
      {!padrao && (
        <>
          <div className="sep" />
          <button type="button" className="it" onClick={() => (voltarAoPadrao(), close())}>
            Restaurar padrão
          </button>
        </>
      )}
    </>
  );
}
