// Área de arrastar e soltar (ou tocar/Enter) para enviar arquivos (DUP-241): era escrita à mão em 5 telas, e em 3 delas
// (`<label>` com `<input hidden>`) o teclado não chegava. Aqui é um `role="button"` com `tabIndex`, Enter e espaço.
import { useRef, useState, type CSSProperties, type DragEvent, type KeyboardEvent, type ReactNode } from "react";
import { arquivosEntregues, teclaAbreSeletor } from "../lib/area-de-soltar.ts";

export function AreaDeSoltar({
  aceita,
  multiplo = false,
  desabilitado = false,
  onArquivos,
  className,
  classeSobre = "sobre",
  style,
  testid,
  testidArquivo,
  children,
}: {
  /** Valor do `accept` do `<input type="file">` (ex.: `.xlsx,.csv`). */
  aceita?: string;
  /** Aceita vários arquivos; senão entrega só o primeiro. */
  multiplo?: boolean;
  /** Sem clique, tecla nem soltar; sai da ordem de tabulação e ganha `aria-disabled`. */
  desabilitado?: boolean;
  /** Recebe os arquivos escolhidos ou soltos (lista vazia se o seletor foi cancelado). */
  onArquivos: (arquivos: File[]) => void;
  /** Classe visual da tela (`dropzone` ou `fis-drop`). */
  className: string;
  /** Classe somada quando há um arquivo sendo arrastado por cima (`over` no `.dropzone`, `sobre` no `.fis-drop`). */
  classeSobre?: string;
  style?: CSSProperties;
  /** `data-testid` da área. */
  testid?: string;
  /** `data-testid` do `<input type="file">` (o que os E2E usam em `setInputFiles`). */
  testidArquivo?: string;
  children: ReactNode;
}) {
  const input = useRef<HTMLInputElement>(null);
  const [sobre, setSobre] = useState(false);
  const abrir = () => {
    if (!desabilitado) input.current?.click();
  };
  const aoSoltar = (e: DragEvent) => {
    e.preventDefault();
    setSobre(false);
    if (!desabilitado) onArquivos(arquivosEntregues(e.dataTransfer.files, multiplo));
  };
  // Como um `<button>` nativo: Enter abre ao apertar (sem repetir); espaço abre ao soltar e não rola a página.
  const espaco = (e: KeyboardEvent) => e.key === " " || e.key === "Spacebar";
  const aoTeclar = (e: KeyboardEvent) => {
    if (e.target !== e.currentTarget || !teclaAbreSeletor(e.key, desabilitado)) return;
    e.preventDefault();
    if (!espaco(e) && !e.repeat) abrir();
  };
  const aoSoltarTecla = (e: KeyboardEvent) => {
    if (e.target === e.currentTarget && espaco(e) && teclaAbreSeletor(e.key, desabilitado)) abrir();
  };
  return (
    <>
      <div
        className={`${className} ${sobre ? classeSobre : ""}`}
        style={style}
        role="button"
        tabIndex={desabilitado ? -1 : 0}
        aria-disabled={desabilitado || undefined}
        onClick={abrir}
        onKeyDown={aoTeclar}
        onKeyUp={aoSoltarTecla}
        onDragOver={(e) => (e.preventDefault(), setSobre(true))}
        onDragLeave={() => setSobre(false)}
        onDrop={aoSoltar}
        data-testid={testid}
      >
        {children}
      </div>
      <input
        ref={input}
        type="file"
        accept={aceita}
        multiple={multiplo}
        hidden
        onChange={(e) => {
          const arquivos = arquivosEntregues(e.target.files, multiplo);
          e.target.value = ""; // escolher o mesmo arquivo de novo dispara de novo
          onArquivos(arquivos);
        }}
        data-testid={testidArquivo}
      />
    </>
  );
}
