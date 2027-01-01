// Leitura de código no celular (CEL-02): a câmera (com lanterna quando o aparelho tem), os avisos de quando ela não abre
// e o campo para digitar, sempre à mão (vale também para o leitor Bluetooth, que funciona como teclado).
// Só apresenta: procurar o código e avisar se achou são da tela, que dá o sinal (som e vibração) por `lib/sinal-leitura`.
import { Barcode } from "@phosphor-icons/react";
import { useId, useRef, useState, type ReactNode } from "react";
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
  /** Liga ou desliga a câmera (padrão: ligada). Desligue ao esconder a aba, trocar de etapa ou abrir um diálogo. */
  ativa?: boolean;
  /** Sobre a imagem («Aponte a câmera para o código de barras»). */
  dica?: string;
  /** Verdadeiro enquanto a tela pergunta algo: os quadros não são lidos. */
  pausado?: { current: boolean };
  /** O mesmo código só vale de novo depois disto (ms): a câmera o enxerga muitas vezes por segundo. */
  repetirApos?: number;
  /** O resultado da última leitura, anunciado ao leitor de tela. */
  resultado?: ReactNode;
  /** Classe extra no parágrafo de resultado (ex.: cor de sucesso/erro). */
  classeResultado?: string;
  /** Câmera em faixa baixa, quando a tela mostra uma lista embaixo. */
  compacto?: boolean;
  /** Rótulo acessível do campo de digitar o código. */
  rotuloCampo?: string;
  /** Placeholder do campo de digitar o código. */
  placeholderCampo?: string;
  /** Rótulo do botão de envio do campo digitado. */
  rotuloBotao?: string;
  /** `data-testid` do campo de digitar o código. */
  testidCampo?: string;
  /** `data-testid` do resultado da leitura. */
  testidResultado?: string;
};

export function Leitor({
  aoLer,
  ativa = true,
  dica = "Aponte a câmera para o código de barras",
  pausado = NUNCA_PAUSADO,
  repetirApos = 2000,
  resultado,
  classeResultado,
  compacto,
  rotuloCampo = "Digitar o código",
  placeholderCampo = "Digitar o código",
  rotuloBotao = "Buscar código",
  testidCampo,
  testidResultado,
}: LeitorProps) {
  const cam = useCamera(ativa, (v) => aoLer(v, "camera"), pausado, { repetirApos });
  const [digitado, setDigitado] = useState("");
  const campo = useRef<HTMLInputElement>(null);
  const idCampo = useId();
  return (
    <div className="cel-leitor" data-testid="cel-leitor" data-fase={cam.fase}>
      <VisorDaCamera
        cam={cam}
        dica={dica}
        testidVideo="cel-leitor-video"
        testidSemCamera="cel-leitor-sem-camera"
        testidLanterna="cel-leitor-lanterna"
        titulos={TITULOS}
        aviso={AVISOS[cam.fase] ?? ""}
        rotuloTentar="Tentar novamente"
        compacto={compacto}
      />
      <p
        className={`cel-leitor-resultado${classeResultado ? ` ${classeResultado}` : ""}`}
        role="status"
        aria-live="polite"
        data-testid={testidResultado}
      >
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
        <label htmlFor={idCampo}>
          <Barcode aria-hidden="true" />
          <input
            ref={campo}
            id={idCampo}
            value={digitado}
            onChange={(e) => setDigitado(e.target.value)}
            enterKeyHint="search"
            autoComplete="off"
            autoCapitalize="characters"
            spellCheck={false}
            aria-label={rotuloCampo}
            placeholder={placeholderCampo}
            data-testid={testidCampo}
          />
        </label>
        <Button type="submit" className="cel-bt">
          {rotuloBotao}
        </Button>
      </form>
    </div>
  );
}
