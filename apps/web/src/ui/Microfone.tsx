// Microfone dos campos de busca (sugestoes-63): toca, fala, e o texto entra no campo. A permissão do navegador só é pedida no toque.
// Usa o reconhecimento do navegador; sem ele, a transcrição do servidor (paga) só para quem já pode usá-la no Assistente e com ela
// ligada na empresa. Sem nenhum dos dois o botão não aparece.
import { Microphone, Stop } from "@phosphor-icons/react";
import { useQuery } from "@tanstack/react-query";
import { useEffect, useRef, useState, type ReactNode } from "react";
import { api, useCan } from "../lib/session";
import type { EstadoDitado } from "../lib/ditado";
import { podeGravarAudio, temReconhecimentoNoNavegador } from "../lib/voz-suporte";
import "./microfone.css";

const carregarVoz = () => import("./microfone-voz");

type Props = {
  aoTexto: (texto: string) => void;
  /** Tela sem sessão (catálogo público): nunca consulta o servidor. */
  soNavegador?: boolean;
};

/**
 * Microfone dentro de um campo de busca que já existe (`children` é o `input`). `linha`: o campo tem largura própria, numa barra.
 * `fechado`: o campo está numa janela fechada que continua montada; o botão sai e a escuta em andamento para.
 */
export function ComMicrofone({ children, linha, fechado, ...props }: Props & { children: ReactNode; linha?: boolean; fechado?: boolean }) {
  return (
    <span className={linha ? "mic-campo linha" : "mic-campo"}>
      {children}
      {!fechado && <Microfone {...props} />}
    </span>
  );
}

export function Microfone(props: Props) {
  if (temReconhecimentoNoNavegador()) return <Botao {...props} />;
  return props.soNavegador || !podeGravarAudio() ? null : <MicrofoneDoServidor {...props} />;
}

function MicrofoneDoServidor(props: Props) {
  const can = useCan();
  const pode = can("ia.usar") && can("vendas.orcamentos.criar");
  // erro-silencioso: só decide se o microfone aparece; sem resposta a busca segue pela digitação
  const vivo = useQuery({ queryKey: ["ia-pedido-vivo"], enabled: pode, staleTime: 60_000, retry: 0, queryFn: () => api.call(api.client.GET("/ia/pedido-vivo")) });
  return pode && vivo.data?.transcricao_servidor ? <Botao {...props} servidor /> : null;
}

const ROTULO: Record<EstadoDitado, string> = { parado: "Buscar por voz", ouvindo: "Encerrar gravação", enviando: "Cancelar a transcrição" };

function Botao({ aoTexto, servidor = false }: Props & { servidor?: boolean }) {
  const [estado, setEstado] = useState<EstadoDitado>("parado");
  const [aviso, setAviso] = useState("");
  const saida = useRef(aoTexto);
  saida.current = aoTexto;
  const ditado = useRef<{ iniciar(): void; parar(): void; cancelar(): void }>(null);
  const modulo = useRef<typeof import("./microfone-voz")>(undefined);
  // baixa antes do toque: iniciar a escuta depois de esperar o download perde o gesto da pessoa no Safari
  const montado = useRef(true);
  useEffect(() => {
    montado.current = true;
    carregarVoz().then((m) => { if (montado.current) modulo.current = m; }).catch(() => {}); // melhor-esforço: o toque tenta de novo e avisa
    return () => { montado.current = false; ditado.current?.cancelar(); };
  }, []);
  useEffect(() => {
    if (!aviso) return;
    // debounce:ok não é digitação: o aviso do microfone some sozinho
    const t = setTimeout(() => setAviso(""), 6000);
    return () => clearTimeout(t);
  }, [aviso]);
  const comecar = (m: typeof import("./microfone-voz")) => {
    // o campo pode ter fechado enquanto o módulo baixava: não abre o microfone sem ninguém olhando
    if (!montado.current) return;
    ditado.current?.cancelar();
    ditado.current = m.ditadoDaBusca(servidor, {
      aoEstado: setEstado,
      aoTexto: (t) => saida.current(t),
      aoFalhar: (motivo, erro) => setAviso(m.avisoDaFalha(motivo, erro)),
    });
    ditado.current.iniciar();
  };
  const tocar = () => {
    setAviso("");
    if (estado === "ouvindo") return ditado.current?.parar();
    if (estado === "enviando") return ditado.current?.cancelar();
    if (!navigator.onLine) return setAviso("Sem conexão. A busca por voz volta após a reconexão.");
    if (modulo.current) return comecar(modulo.current);
    carregarVoz().then((m) => comecar((modulo.current = m))).catch(() => setAviso("Não foi possível iniciar a busca por voz. Tente novamente."));
  };
  return (
    <span className="mic">
      {/* sem tirar o foco do campo: a lista de sugestões continua aberta */}
      <button type="button" className={`mic-bt ${estado}`} aria-label={ROTULO[estado]} title={ROTULO[estado]} aria-pressed={estado !== "parado"} onMouseDown={(e) => e.preventDefault()} onClick={tocar}>
        {estado === "parado" ? <Microphone className="ic" /> : <Stop className="ic" weight="fill" />}
      </button>
      {/* `aria-live` sem papel: um segundo `status` em cada campo de busca embaralhava os avisos da tela */}
      <span className="mic-aviso" aria-live="polite">{estado === "ouvindo" ? "Ouvindo…" : estado === "enviando" ? "Transcrevendo…" : aviso}</span>
    </span>
  );
}
