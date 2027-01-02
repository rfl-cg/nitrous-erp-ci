import { WifiHigh, WifiSlash } from "@phosphor-icons/react";
import { useEffect, useRef, useState } from "react";
import { useRede } from "../lib/offline/rede";
import "./faixa-sem-conexao.css";

const VOLTOU_MS = 3000;

/**
 * ROB-22: faixa «Sem conexão. Verificando…» da casca (computador, tablet e celular), em cima do estado que o Modo vendedor já usa
 * (`useRede`: o evento do navegador, buscas que falham por rede e a sonda de volta). Ao voltar, mostra «Conexão restabelecida» por 3 s.
 * Fica sobre o conteúdo (position: fixed, sem deslocar a página), abaixo da barra superior e acima do dock; o Modo vendedor tem o
 * indicador próprio (`IndicadorBarra`) e a casca dele não monta esta faixa.
 */
export default function FaixaSemConexao() {
  const { online } = useRede();
  const [fase, setFase] = useState<"oculta" | "off" | "voltou">("oculta");
  const eraOffline = useRef(false);

  useEffect(() => {
    if (!online) {
      eraOffline.current = true;
      setFase("off");
      return;
    }
    if (!eraOffline.current) return;
    eraOffline.current = false;
    setFase("voltou");
    const t = setTimeout(() => setFase("oculta"), VOLTOU_MS); // debounce:ok prazo de exibição do «voltou», não digitação
    return () => clearTimeout(t);
  }, [online]);

  const aberta = fase !== "oculta";
  return (
    <div className="faixa-rede" data-aberta={aberta} data-fase={fase} role="status" aria-live="polite" data-testid="faixa-sem-conexao">
      {aberta && (
        <div className="faixa-rede-in">
          {fase === "off" ? <WifiSlash className="ic" aria-hidden /> : <WifiHigh className="ic" aria-hidden />}
          <span>{fase === "off" ? "Sem conexão. Verificando…" : "Conexão restabelecida"}</span>
        </div>
      )}
    </div>
  );
}
