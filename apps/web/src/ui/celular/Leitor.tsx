// Leitura de código no celular (CEL-02): a câmera (com lanterna quando o aparelho tem), os avisos de quando ela não abre
// e o campo para digitar, sempre à mão (vale também para o leitor Bluetooth, que funciona como teclado).
// Só apresenta: procurar o código e avisar se achou são da tela, que dá o sinal (som e vibração) por `lib/sinal-leitura`.
import { Barcode } from "@phosphor-icons/react";
import { useRef, useState, type ReactNode } from "react";
import { useCamera, type FaseCamera } from "../../pages/campo/useCamera";
import { Button } from "../ui";
import { VisorDaCamera } from "./VisorDaCamera";
import "./celular.css";
import "./leitor.css";

const TITULOS: Partial<Record<FaseCamera, string>> = {
  negada: "Câmera bloqueada",
  inseguro: "Conexão segura necessária",
  "sem-camera": "Nenhuma câmera encontrada",
  erro: "Não foi possível iniciar a leitura",
};
const AVISOS: Partial<Record<FaseCamera, string>> = {
  negada: "Permita o uso da câmera nas permissões do navegador ou digite o código abaixo.",
  inseguro: "Acesse o sistema pelo endereço https ou digite o código abaixo.",
  "sem-camera": "Digite o código abaixo ou use um leitor Bluetooth.",
  erro: "Tente novamente ou digite o código abaixo.",
};
const NUNCA_PAUSADO = { current: false };

export type LeitorProps = {
  aoLer: (codigo: string, origem: "camera" | "digitado") => void;
  /** Sobre a imagem («Aponte a câmera para o código de barras»). */
  dica?: string;
  /** Verdadeiro enquanto a tela pergunta algo: os quadros não são lidos. */
  pausado?: { current: boolean };
  /** O mesmo código só vale de novo depois disto (ms): a câmera o enxerga muitas vezes por segundo. */
  repetirApos?: number;
  /** O resultado da última leitura, anunciado ao leitor de tela. */
  resultado?: ReactNode;
  /** Câmera em faixa baixa, quando a tela mostra uma lista embaixo. */
  compacto?: boolean;
};

export function Leitor({ aoLer, dica = "Aponte a câmera para o código de barras", pausado = NUNCA_PAUSADO, repetirApos = 2000, resultado, compacto }: LeitorProps) {
  const cam = useCamera(true, (v) => aoLer(v, "camera"), pausado, { repetirApos });
  const [digitado, setDigitado] = useState("");
  const campo = useRef<HTMLInputElement>(null);
  return (
    <div className="cel-leitor" data-testid="cel-leitor" data-fase={cam.fase}>
      <VisorDaCamera cam={cam} dica={dica} testidVideo="cel-leitor-video" testidSemCamera="cel-leitor-sem-camera" testidLanterna="cel-leitor-lanterna" titulos={TITULOS} aviso={AVISOS[cam.fase] ?? ""} rotuloTentar="Tentar novamente" compacto={compacto} />
      <p className="cel-leitor-resultado" role="status" aria-live="polite">
        {resultado}
      </p>
      <form
        className="cel-leitor-digitar"
        onSubmit={(e) => {
          e.preventDefault();
          const v = digitado.trim();
          if (!v) return campo.current?.focus();
          setDigitado("");
          aoLer(v, "digitado");
        }}
      >
        <label>
          <Barcode aria-hidden="true" />
          <input ref={campo} value={digitado} onChange={(e) => setDigitado(e.target.value)} enterKeyHint="search" autoComplete="off" autoCapitalize="characters" spellCheck={false} aria-label="Digitar o código" placeholder="Digitar o código" />
        </label>
        <Button type="submit" className="cel-bt">
          Buscar código
        </Button>
      </form>
    </div>
  );
}
