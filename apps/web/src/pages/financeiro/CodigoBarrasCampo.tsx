import type { Schemas } from "@nitrous/api-client";
import { Camera } from "@phosphor-icons/react";
import { useRef, useState } from "react";
import { api } from "../../lib/session";
import { brl, digits } from "../../lib/format";
import { Field, Input, Sheet } from "../../ui/ui";
import { CameraLeitor } from "../campo/CameraLeitor";
import { useCamera } from "../campo/useCamera";
import { dataBRd, errosDe } from "./comum";

export type CodigoLido = Schemas["CodigoBarrasLido"];

const TAMANHOS = [44, 47, 48]; // código de barras, linha digitável de banco, linha digitável de convênio
const temCamera = () => typeof navigator !== "undefined" && !!navigator.mediaDevices?.getUserMedia;

/**
 * FIN-03: «Código de barras / linha digitável» da conta a pagar. Colar (ou digitar) o código, ou ler pela câmera, chama o servidor
 * (`ler-codigo`, o mesmo que o MCP usa), que confere os dígitos verificadores e devolve vencimento, valor e banco; o formulário preenche.
 */
export function CodigoBarrasCampo({ valor, onChange, onLido, erro, lancamentoId }: { valor: string; onChange: (v: string) => void; onLido: (l: CodigoLido) => void; erro?: string; lancamentoId?: string }) {
  const [lido, setLido] = useState<CodigoLido | null>(null);
  const [msg, setMsg] = useState("");
  const [camera, setCamera] = useState(false);
  const conferido = useRef(""); // o último texto já conferido (evita ler de novo ao sair do campo)
  const digitado = useRef(false); // só texto digitado, colado ou lido pela câmera preenche o formulário: o código que veio salvo da edição, não

  async function ler(texto: string): Promise<CodigoLido | null> {
    const d = digits(texto);
    conferido.current = d;
    if (!d) {
      setLido(null);
      setMsg("");
      return null;
    }
    try {
      const r = await api.call(api.client.POST("/financeiro/contas-a-pagar/ler-codigo", { body: { codigo: texto, lancamento_id: lancamentoId } }));
      if (conferido.current !== d) return null; // o campo mudou enquanto o servidor respondia
      setLido(r);
      setMsg("");
      onLido(r);
      return r;
    } catch (e) {
      if (conferido.current !== d) return null;
      setLido(null);
      setMsg(errosDe(e).codigo ?? errosDe(e)._ ?? "Não foi possível ler o código.");
      return null;
    }
  }

  function mudou(texto: string) {
    onChange(texto);
    digitado.current = true;
    setLido(null);
    setMsg("");
    conferido.current = "";
    if (TAMANHOS.includes(digits(texto).length)) void ler(texto);
  }

  const resumo = lido
    ? [lido.banco ? `${lido.banco} · ${lido.banco_nome}` : lido.banco_nome ? `Convênio · ${lido.banco_nome}` : "Convênio", lido.vencimento ? `vence em ${dataBRd(lido.vencimento)}` : "sem data de vencimento", lido.valor ? brl(Number(lido.valor)) : "valor livre"].join(" · ")
    : "";

  return (
    <>
      <Field como="div" label="Código de barras / linha digitável" span={4} error={erro ?? msg} hint={resumo ? undefined : "Cole a linha digitável do boleto ou da conta: vencimento e valor são preenchidos."}>
        <span className="fin-barras">
          <Input
            aria-label="Código de barras / linha digitável"
            value={valor}
            onChange={(e) => mudou(e.target.value)}
            onBlur={() => {
              if (digitado.current && digits(valor) && conferido.current !== digits(valor)) void ler(valor);
            }}
            inputMode="numeric"
            autoComplete="off"
            spellCheck={false}
            placeholder="00000.00000 00000.000000 00000.000000 0 00000000000000"
            data-testid="lanc-codigo-barras"
          />
          {temCamera() && (
            <button type="button" className="btn" onClick={() => setCamera(true)} data-testid="lanc-ler-camera">
              <Camera className="ic" /> Ler com a câmera
            </button>
          )}
        </span>
        {lido?.ja_cadastrado && (
          <small className="err" role="status" data-testid="lanc-codigo-repetido">
            Atenção: já existe uma conta a pagar em aberto com este código ({lido.ja_cadastrado}).
          </small>
        )}
        {resumo && !erro && !msg && (
          <small className="hint" data-testid="lanc-codigo-resumo">
            {resumo}
          </small>
        )}
      </Field>
      <Sheet open={camera} onClose={() => setCamera(false)} title="Ler código do boleto">
        <CorpoCamera
          aoLer={async (texto) => {
            const r = await ler(texto);
            if (r) {
              digitado.current = true;
              onChange(r.codigo_barras);
              setCamera(false);
            }
          }}
        />
      </Sheet>
    </>
  );
}

function CorpoCamera({ aoLer }: { aoLer: (texto: string) => Promise<void> }) {
  const pausado = useRef(false);
  const cam = useCamera(true, (v) => {
    // a câmera também enxerga outros códigos (QR do Pix, EAN do produto): só vale o que tem o tamanho de um boleto
    if (pausado.current || !TAMANHOS.includes(digits(v).length)) return;
    pausado.current = true;
    void aoLer(v).finally(() => (pausado.current = false));
  }, pausado);
  return <CameraLeitor cam={cam} dica="Aponte para o código de barras do boleto" testidVideo="lanc-camera-video" testidSemCamera="lanc-sem-camera" aviso="Feche esta janela e cole a linha digitável no campo." />;
}
