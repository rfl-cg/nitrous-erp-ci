// PRINT-02: a impressão das telas de relatório leva a mesma identificação do PDF («exportar_marca»): o texto na diagonal e no rodapé de
// cada folha. Quando a empresa controla a saída (motivo, aprovação ou identificação) e a impressão não foi autorizada, o que o navegador
// imprimir por fora (Ctrl+P, menu) traz só o aviso. O estilo está em `pages/relatorios/relatorios.css`.

/** Texto como string de CSS (o rodapé de cada folha vai por `@page`, que não aceita HTML). */
export const cssTexto = (s: string) => `"${s.replace(/[\\"<>\n\r]/g, (c) => `\\${c.charCodeAt(0).toString(16)} `)}"`;

export function MarcaImpressao({ controlada, origem }: { controlada?: boolean; origem: string | null }) {
  if (origem === null) {
    return controlada ? (
      <p className="imp-bloqueio" data-testid="impressao-bloqueio">
        Para imprimir este relatório, use o botão de imprimir da tela: a empresa controla o conteúdo impresso.
      </p>
    ) : null;
  }
  if (!origem) return null;
  return (
    <>
      {/* Chrome e Edge repetem este rodapé em toda folha; nos demais sobra o texto no fim do relatório e a diagonal */}
      <style>{`@media print { @page { @bottom-left { content: ${cssTexto(origem)}; font: 8pt Helvetica, Arial, sans-serif; color: #6e767e; } } }`}</style>
      <div className="imp-marca" aria-hidden="true">
        {/* encolhe para caber na largura da folha (a diagonal do PDF faz o mesmo) */}
        <span style={{ fontSize: `min(28pt, ${(170 / origem.length).toFixed(2)}vw)` }} data-testid="impressao-marca">{origem}</span>
      </div>
      <p className="imp-rodape" data-testid="impressao-rodape">{origem}</p>
    </>
  );
}
