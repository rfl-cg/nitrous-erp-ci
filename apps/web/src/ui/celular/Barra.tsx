// A barra de baixo do celular (CEL-02), sempre encostada na borda: nunca uma pílula flutuando.
// - `BarraInferior`: os lugares do sistema (até cinco), em telas de lista e início. Quem vê o quê é de quem usa (CEL-01).
// - `RodapeTarefa`: dentro de uma tarefa, o total e o botão da ação tomam o lugar dela. O que falta aparece no próprio
//   botão, e tocar nele leva ao campo. O principal não aceita o segundo toque: ver `usePrincipalProtegido`.
import type { Icon, IconWeight } from "@phosphor-icons/react";
import { useRef, useState, type MouseEvent, type ReactNode } from "react";
import { Button, Motivo } from "../ui";
import { useEsperaDoToque } from "../useEsperaDoToque";
import type { Falta } from "./passos";
import "./celular.css";

export type Lugar = {
  id: string;
  rotulo: string;
  icone: Icon;
  aoTocar: () => void;
  /** Com endereço, o lugar é um link (abrir em outra aba continua funcionando). */
  href?: string;
  ativo?: boolean;
  /** O botão do meio, o que cria («Novo», «Vender», «Ler código»). */
  destaque?: boolean;
  /** Peso do ícone quando o lugar é o atual ou o destaque. Padrão `fill`; o ícone de Menu fica `regular`. */
  peso?: IconWeight;
  selo?: number;
};

function LugarDaBarra({ rotulo, icone: Icone, aoTocar, href, ativo, destaque, peso = "fill", selo }: Lugar) {
  const conteudo = (
    <span className="cel-lugar-in">
      <Icone aria-hidden="true" weight={ativo || destaque ? peso : "regular"} />
      <span className="cel-lugar-nome">{rotulo}</span>
      {selo ? <span className="cel-selo">{selo}</span> : null}
    </span>
  );
  const classe = `cel-lugar ${destaque ? "destaque" : ""}`;
  const nome = selo ? `${rotulo} (${selo})` : undefined; // o leitor de tela ouve a contagem separada do nome
  if (href === undefined)
    return (
      <button type="button" className={classe} aria-current={ativo ? "page" : undefined} aria-label={nome} onClick={aoTocar}>
        {conteudo}
      </button>
    );
  const seguir = (e: MouseEvent) => {
    if (e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return; // o navegador abre em outra aba
    e.preventDefault();
    aoTocar();
  };
  return (
    <a className={classe} href={href} aria-current={ativo ? "page" : undefined} aria-label={nome} onClick={seguir}>
      {conteudo}
    </a>
  );
}

export function BarraInferior({ lugares, rotulo = "Principal" }: { lugares: readonly Lugar[]; rotulo?: string }) {
  return (
    <nav className="cel-barra" aria-label={rotulo}>
      {lugares.map((l) => (
        <LugarDaBarra key={l.id} {...l} />
      ))}
    </nav>
  );
}

export type AcaoPrincipal = {
  /** Chave da ação para a proteção contra toque duplo, quando o rótulo se repete entre telas («Continuar») ou carrega um
   *  valor que muda sem a ação mudar. Padrão: o rótulo. */
  id?: string;
  rotulo: string;
  /** Antes do rótulo («Vender», «Confirmar»); some enquanto houver pendência. */
  icone?: Icon;
  /** Devolvendo uma promessa, o rodapé fica ocupado até ela terminar (com erro também) e não repete a ação. Só a ação
   *  que grava devolve promessa; navegação usa `void`. */
  aoTocar: () => void | Promise<unknown>;
  /** Gravando: o botão mostra o giro com `rotuloCarregando` e ignora novos toques. */
  carregando?: boolean;
  /** Padrão «Salvando…»; quando a ação é outra, diga qual («Enviando…»). */
  rotuloCarregando?: string;
  /** Enquanto houver pendência, o botão diz o que falta e leva até lá em vez de agir. */
  falta?: Falta | null;
  /** Só quando a própria tela já diz ao lado por que não dá para agir (aviso no campo): o botão fica desabilitado. */
  desabilitado?: boolean;
  /** Por que o botão está desabilitado, quando a tela não diz ao lado: `id` do texto e a frase (aparece só com
   *  `desabilitado` e com frase). */
  motivo?: { id: string; texto?: string };
  /** `data-testid` do botão. */
  testid?: string;
};

/** A ação que fica à esquerda da principal («Voltar», «Recusar», «Enviar»). */
export type AcaoSecundaria = Pick<AcaoPrincipal, "id" | "rotulo" | "icone" | "carregando" | "rotuloCarregando" | "desabilitado" | "testid"> & {
  aoTocar: () => unknown;
  /** Quando verdadeiro, aplica a mesma espera de 500 ms da ação principal contra toque duplo ao trocar de registro. */
  protegido?: boolean;
};

export type RodapeTarefaProps = {
  /** Escolhas que valem para a ação (formato da etiqueta), numa linha própria antes dos botões. */
  acima?: ReactNode;
  /** Total ou contagem ao lado do botão («Total», «R$ 979,90»). */
  resumo?: { rotulo: string; valor: string };
  /** Antes do principal, em contorno. */
  secundaria?: AcaoSecundaria;
  acao: AcaoPrincipal;
  /** Depois do principal: o botão «Mais ações» e outros só de ícone. */
  children?: ReactNode;
  /** `data-testid` do rodapé, quando a tela precisa de um nome próprio (barra de lote). */
  testid?: string;
};

/**
 * O segundo toque de quem tocou duas vezes (ou tocou de novo porque a tela demorou) não pode cair na ação que apareceu no
 * mesmo lugar: «Revisar pedido» vira «Registrar venda». O botão fica `aria-disabled` (sem mudar de aparência e sem perder o
 * foco) e ignora o toque logo depois de montar ou de trocar de ação (`useEsperaDoToque`), e enquanto a promessa de `agir`
 * não termina. `chave` diz qual é a ação; `null` é o botão sem proteção, que só repassa o toque.
 */
function useToqueProtegido(chave: string | null, agir: () => unknown) {
  const travado = useEsperaDoToque(chave) && chave !== null;
  const emCurso = useRef(false); // o segundo toque pode chegar antes do novo desenho
  const [aguardando, setAguardando] = useState(false);

  const tocar = () => {
    if (chave !== null && (travado || emCurso.current)) return;
    const feito = agir();
    if (chave === null || typeof (feito as PromiseLike<unknown> | undefined)?.then !== "function") return;
    emCurso.current = true;
    setAguardando(true);
    void Promise.resolve(feito).finally(() => {
      emCurso.current = false;
      setAguardando(false);
    });
  };
  return { travado, aguardando, tocar };
}

export function RodapeTarefa({ acima, resumo, secundaria, acao, children, testid = "rodape-tarefa" }: RodapeTarefaProps) {
  const { falta, icone: Icone, rotuloCarregando = "Salvando…" } = acao;
  const { travado, aguardando, tocar } = useToqueProtegido(JSON.stringify([acao.id ?? acao.rotulo, acao.falta?.texto]), () => (acao.falta ? void acao.falta.ir() : acao.aoTocar()));
  const sec = useToqueProtegido(secundaria?.protegido ? (secundaria.id ?? secundaria.rotulo) : null, () => secundaria?.aoTocar());
  const carregando = acao.carregando || aguardando;
  const carregandoSec = !!secundaria?.carregando || sec.aguardando;
  const IconeSec = secundaria?.icone;
  const motivo = acao.desabilitado && acao.motivo?.texto ? acao.motivo : undefined;
  return (
    <div className="cel-rodape" data-testid={testid}>
      {acima}
      {resumo && (
        <p className="cel-rodape-resumo">
          <span>{resumo.rotulo}</span>
          <strong>{resumo.valor}</strong>
        </p>
      )}
      {secundaria && (
        <Button
          type="button"
          className="cel-bt alto"
          carregando={carregandoSec}
          aria-disabled={sec.travado || undefined}
          disabled={secundaria.desabilitado}
          onClick={sec.tocar}
          data-testid={secundaria.testid}
        >
          {!carregandoSec && IconeSec && <IconeSec aria-hidden="true" />}
          {carregandoSec ? (secundaria.rotuloCarregando ?? "Salvando…") : secundaria.rotulo}
        </Button>
      )}
      {/* a pendência não desabilita: o botão funciona (leva ao campo) e o nome dele é a pendência. O `aria-disabled` daqui
          é só o instante da proteção contra o toque duplo */}
      <Button type="button" className="cel-bt primary alto" data-falta={falta ? "" : undefined} carregando={carregando} aria-disabled={travado || undefined} disabled={acao.desabilitado} title={motivo?.texto} aria-describedby={motivo?.id} onClick={tocar} data-testid={acao.testid}>
        {!falta && !carregando && Icone && <Icone aria-hidden="true" />}
        {aguardando ? rotuloCarregando : falta ? falta.texto : carregando ? rotuloCarregando : acao.rotulo}
      </Button>
      {children}
      {motivo && <Motivo id={motivo.id}>{motivo.texto}</Motivo>}
    </div>
  );
}
