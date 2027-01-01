import { useCallback, useEffect, useRef, useState } from "react";
import { reconhecedorNavegador, reconhecedorServidor, sintetizadorNavegador, type Reconhecedor, type Transporte } from "../../lib/voz";
import { gravar, ler } from "../../lib/armazenamento";

export type EstadoVoz = "parado" | "ouvindo" | "enviando";

/**
 * Pressionar para falar. Usa o reconhecimento do navegador (pt-BR) e, sem ele, o servidor (se estiver ligado). O texto NUNCA segue
 * sozinho: vira `transcricao`, que a pessoa confere, edita e envia (ou descarta).
 */
export function useVoz(transporte: Transporte, servidorLigado: boolean, online: boolean) {
  const [estado, setEstado] = useState<EstadoVoz>("parado");
  const [parcial, setParcial] = useState("");
  const [transcricao, setTranscricao] = useState<{ texto: string; servidor: boolean } | null>(null);
  const [erro, setErro] = useState("");
  const rec = useRef<Reconhecedor | null>(null);
  const tipo = reconhecedorNavegador() ? "navegador" : servidorLigado ? "servidor" : null;
  const suportado = tipo !== null;

  const iniciar = useCallback(async () => {
    if (estado !== "parado") return;
    if (!online) return setErro("Sem conexão: a voz fica disponível após a reconexão.");
    const r = reconhecedorNavegador() ?? (servidorLigado ? reconhecedorServidor(transporte) : null);
    if (!r) return setErro("Este aparelho não reconhece voz e o servidor não transcreve. Digite o pedido.");
    rec.current = r;
    setErro("");
    setParcial("");
    setTranscricao(null);
    setEstado("ouvindo");
    await r.iniciar({
      aoParcial: setParcial,
      aoFinal: (texto) => setTranscricao({ texto, servidor: r.tipo === "servidor" }),
      aoErro: (m) => setErro(m === "permissao" ? "Sem permissão para usar o microfone. Libere nas configurações do navegador." : m === "sem-fala" ? "Nenhuma fala reconhecida. Tente novamente." : m === "rede" ? "A voz exige conexão com a internet." : "Não foi possível ouvir. Tente novamente ou digite."),
      aoFim: () => { setEstado("parado"); setParcial(""); },
    });
  }, [estado, online, servidorLigado, transporte]);

  const parar = useCallback(() => {
    if (!rec.current) return;
    setEstado((e) => (e === "ouvindo" && rec.current?.tipo === "servidor" ? "enviando" : e));
    rec.current.parar();
  }, []);
  const cancelar = useCallback(() => { rec.current?.cancelar(); setEstado("parado"); setParcial(""); }, []);
  useEffect(() => () => rec.current?.cancelar(), []);

  return { estado, parcial, transcricao, setTranscricao, erro, setErro, suportado, tipo, iniciar, parar, cancelar };
}

/** «Ler em voz alta»: a preferência vale para a sessão do navegador. */
export function useLeitura() {
  const [ligada, setLigada] = useState(() => ler("sessao", "nitrous:ia-voz") === "1");
  const s = useRef(sintetizadorNavegador());
  const alternar = () => {
    setLigada((v) => {
      const n = !v;
      gravar("sessao", "nitrous:ia-voz", n ? "1" : "0");
      if (!n) s.current.parar();
      return n;
    });
  };
  return { ligada, alternar, suportado: s.current.suportado, falar: (t: string) => { if (ligada) s.current.falar(t); }, parar: () => s.current.parar() };
}
