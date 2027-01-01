// A ficha de um registro no celular (CEL-02): quem é (título e subtítulo), os atalhos de contato, os dados principais,
// as seções, uma ação principal no pé e as demais numa folha. Só apresenta: quem busca e decide o que aparece é a tela.
import { DotsThreeVertical, type Icon } from "@phosphor-icons/react";
import { useState, type ReactNode } from "react";
import { CorpoDaLista } from "../CorpoDaLista";
import type { ConsultaComErro } from "../ErroCarregar";
import { RodapeTarefa, type AcaoPrincipal, type AcaoSecundaria } from "./Barra";
import { EsqueletoLista } from "./Estados";
import { FolhaDeAcoes, type AcaoDaFolha } from "./Folha";
import { Tela } from "./Tela";
import { Topo, type AcaoTopo, type TopoProps } from "./Topo";
import type { Tom } from "./Linha";
import "./celular.css";
import "./ficha.css";

export type Atalho = { rotulo: string; icone: Icon } & ({ href: string; aoTocar?: never } | { href?: never; aoTocar: () => void });

export type FichaProps = Pick<TopoProps, "titulo" | "subtitulo" | "aoVoltar" | "acoes"> & {
  /** Nome para lembrar a rolagem («cliente:123»). */
  nome: string;
  /** Até três («WhatsApp», «Ligar», «Rota»). */
  atalhos?: readonly Atalho[];
  /** Os dados principais, rótulo e valor. */
  dados?: readonly { rotulo: string; valor: ReactNode; tom?: Tom }[];
  acao?: AcaoPrincipal;
  /** À esquerda da principal; só aparece com ela. */
  secundaria?: AcaoSecundaria;
  outrasAcoes?: readonly AcaoDaFolha[];
  /** `data-testid` do botão «Mais ações». */
  testidOutras?: string;
  /** Enquanto carrega ou se falhar, no lugar do conteúdo. */
  consulta?: ConsultaComErro;
  /** Completa «Não foi possível carregar …» («o cliente»). */
  oque?: string;
  children?: ReactNode;
};

const PRONTA: ConsultaComErro = { isLoading: false, isError: false, data: true, error: null, refetch: () => undefined };

export function Ficha({ nome, titulo, subtitulo, aoVoltar, acoes, atalhos, dados, acao, secundaria, outrasAcoes, testidOutras, consulta = PRONTA, oque = "a ficha", children }: FichaProps) {
  const [outras, setOutras] = useState(false);
  const pronta = !consulta.isLoading && !(consulta.isError && consulta.data === undefined);
  const temOutras = pronta && Boolean(outrasAcoes?.length);
  const botaoOutras = temOutras && (
    <button type="button" className="cel-topo-bt cel-ficha-mais" aria-label="Mais ações" aria-haspopup="dialog" data-testid={testidOutras} onClick={() => setOutras(true)}>
      <DotsThreeVertical aria-hidden="true" weight="bold" />
    </button>
  );
  // sem ação principal no pé (ex.: fornecedor), «Mais ações» vai para o alto e não há rodapé só com «⋮»
  const acoesTopo: readonly [AcaoTopo?, AcaoTopo?] | undefined =
    temOutras && !acao ? [acoes?.find(Boolean), { rotulo: "Mais ações", icone: DotsThreeVertical, aoTocar: () => setOutras(true), abre: "dialog", testid: testidOutras }] : acoes;
  return (
    <Tela
      nome={nome}
      topo={<Topo titulo={titulo} subtitulo={subtitulo} aoVoltar={aoVoltar} acoes={acoesTopo} />}
      rodape={pronta && acao ? <RodapeTarefa secundaria={secundaria} acao={acao}>{botaoOutras}</RodapeTarefa> : null}
    >
      <CorpoDaLista q={consulta} oque={oque} carregando={<EsqueletoLista />}>
        {() => (
          <>
            {atalhos && atalhos.length > 0 && (
              <div className="cel-atalhos">
                {atalhos.map(({ rotulo, icone: Icone, href, aoTocar }) =>
                  href === undefined ? (
                    <button key={rotulo} type="button" className="btn cel-bt" onClick={aoTocar}>
                      <Icone aria-hidden="true" />
                      {rotulo}
                    </button>
                  ) : (
                    <a key={rotulo} className="btn cel-bt" href={href} {...(href.startsWith("http") ? { target: "_blank", rel: "noreferrer" } : {})}>
                      <Icone aria-hidden="true" />
                      {rotulo}
                    </a>
                  ),
                )}
              </div>
            )}
            {dados && dados.length > 0 && (
              <dl className="cel-cartao cel-dados">
                {dados.map((d) => (
                  <div key={d.rotulo}>
                    <dt>{d.rotulo}</dt>
                    <dd data-tom={d.tom}>{d.valor}</dd>
                  </div>
                ))}
              </dl>
            )}
            {children}
          </>
        )}
      </CorpoDaLista>
      {outrasAcoes && <FolhaDeAcoes aberta={outras} onFechar={() => setOutras(false)} acoes={outrasAcoes} />}
    </Tela>
  );
}
