// Novo cadastro e edição no celular (CEL-04), pelos moldes `Passos` (3 etapas) e `FormularioPartes`. Só apresenta: os campos, a
// consulta do CNPJ, o aviso de documento repetido e a gravação são os do `PessoaForm`, que entrega as seções prontas.
import { flushSync } from "react-dom";
import { ListChecks, Plus, SquaresFour } from "@phosphor-icons/react";
import { useEffect, useState, type KeyboardEvent, type MutableRefObject, type ReactNode } from "react";
import type { Etapa } from "../../ui/Assistente";
import { FormularioPartes, type Parte } from "../../ui/celular/FormularioPartes";
import { Passos, type Passo } from "../../ui/celular/Passos";
import type { Falta } from "../../ui/celular/passos";
import { historicoAssentado } from "../../ui/layers";
import { PAPEIS, type TipoPessoaRota } from "./comum";
import "../../ui/assistente.css";
import "./cadastro-celular.css";

export type SecoesPessoa = {
  dados: ReactNode;
  enderecos: ReactNode;
  contatos: ReactNode;
  /** Crédito, venda, pagamento e compras (conforme o cadastro). */
  condicoes: ReactNode;
  /** Campos extras, foto e anexos e observações. */
  complementos: ReactNode;
};

export type PessoaFormCelularProps = {
  rota: TipoPessoaRota;
  id?: string;
  /** Nome gravado, no alto da edição. */
  nome?: string;
  /** Cadastro novo por etapas; falso: por partes (edição e «Formulário completo»). */
  etapas: boolean;
  secoes: SecoesPessoa;
  /** Etapa 1; `seguir` leva à etapa 2 («Pessoa estrangeira»). */
  documento: (seguir: () => void) => ReactNode;
  /** O que o passo a passo do computador diz sobre o documento: título e explicação. */
  orientacaoDocumento?: Pick<Etapa, "cabecalho" | "texto">;
  /** O que falta para sair da etapa 1. */
  faltaDocumento: Falta | null;
  faltaNome: boolean;
  /** Ao deixar a etapa 1: consulta o CNPJ ou desfaz a consulta anterior. */
  aoSairDoDocumento: () => void;
  /** No alto da etapa 2: o andamento da consulta e o documento escolhido. */
  cabecalhoDados: (alterar: () => void) => ReactNode;
  revisao: (ir: (etapa: string) => void) => ReactNode;
  /** A gravação recusada pergunta em que etapa (ou parte) está o campo; `true`: mudou e a tela precisa pintar antes de rolar. */
  irAoErro: MutableRefObject<((campo: Element | null, documento: boolean) => boolean) | undefined>;
  salvar: (eNovo?: boolean) => void;
  salvando: boolean;
  saida: { node: ReactNode };
  /** Campos recusados na última gravação: a aba da parte onde estão avisa. */
  erros: Record<string, string>;
  aoVoltar: () => void;
  /** Antes de trocar de tela: esta registra como desfazer as entradas que as etapas puseram no histórico. */
  antesDeSair: MutableRefObject<(() => Promise<void>) | undefined>;
  irCompleto?: () => void;
  /** Volta ao passo a passo e diz em qual etapa do celular retomar. */
  irEtapas?: () => Promise<number>;
};

const ETAPA_DO_BLOCO: Record<string, number> = { documento: 0, dados: 1, contato: 1, endereco: 1, credito: 2, anexos: 2, revisao: 2 };

/** A parte de cada campo recusado (o que não está aqui fica em «Dados gerais»). */
const PARTE_DO_ERRO: [RegExp, string][] = [
  [/^enderecos/, "endereco"],
  [/^contatos/, "contato"],
  [/^(limite_credito|matriz_id|permite_exceder_limite|condicao_pagamento_id|venda_|compra_)/, "credito"],
  [/^(campos_extras|observacoes|aviso_venda)/, "anexos"],
];

export default function PessoaFormCelular(p: PessoaFormCelularProps) {
  const cfg = PAPEIS[p.rota];
  const titulo = p.id ? `Editar ${cfg.nome}` : `Nov${cfg.artigo} ${cfg.nome}`;
  const [passo, setPasso] = useState(0);
  const [parte, setParte] = useState("dados");

  useEffect(() => {
    p.irAoErro.current = (campo, documento) => {
      const onde = documento ? "documento" : campo?.closest("[data-parte]")?.getAttribute("data-parte");
      if (!onde) return false;
      if (p.etapas) {
        const i = ETAPA_DO_BLOCO[onde] ?? passo;
        setPasso(i);
        return i !== passo;
      }
      const alvo = documento ? "dados" : onde;
      setParte(alvo);
      return alvo !== parte;
    };
  });

  useEffect(() => {
    p.antesDeSair.current = async () => {
      // pinta na hora: fora de um evento o React adiaria, e a espera abaixo terminaria antes de as etapas saírem do histórico
      flushSync(() => setPasso(0));
      await historicoAssentado();
    };
  });

  const ir = (i: number) => {
    if (passo === 0 && i > 0) p.aoSairDoDocumento();
    setPasso(i);
  };
  const faltaNome: Falta | null = p.faltaNome ? { texto: "Informe o nome", ir: () => document.querySelector<HTMLElement>("[data-testid=nome]")?.focus() } : null;

  const bloco = (nome: string, filhos: ReactNode) => (
    <div className="cf-bloco" data-parte={nome}>
      {filhos}
    </div>
  );

  const salvarENovo = (
    <button type="button" className="btn cel-bt largo" onClick={() => p.salvar(true)} disabled={p.salvando}>
      <Plus aria-hidden="true" />
      Salvar e novo
    </button>
  );

  if (p.etapas) {
    const passos: Passo[] = [
      {
        id: "documento",
        titulo: "Documento",
        falta: p.faltaDocumento,
        conteudo: bloco(
          "documento",
          <>
            {p.orientacaoDocumento && (
              <div className="cf-orientacao">
                <h2>{p.orientacaoDocumento.cabecalho}</h2>
                <p>{p.orientacaoDocumento.texto}</p>
              </div>
            )}
            {p.documento(() => setPasso(1))}
          </>,
        ),
      },
      {
        id: "dados",
        titulo: "Dados e endereço",
        falta: faltaNome,
        conteudo: bloco(
          "dados",
          <>
            {p.cabecalhoDados(() => setPasso(0))}
            {p.secoes.dados}
            {p.secoes.enderecos}
            {p.secoes.contatos}
          </>,
        ),
      },
      {
        id: "complementos",
        titulo: "Dados complementares",
        conteudo: bloco(
          "credito",
          <>
            {p.secoes.condicoes}
            {p.secoes.complementos}
            {p.revisao((etapa) => setPasso(ETAPA_DO_BLOCO[etapa] ?? 1))}
            {salvarENovo}
          </>,
        ),
      },
    ];
    // como no assistente do computador: «Enter» (o «Ir» do teclado do aparelho) segue quando a etapa permite
    const comEnter = (e: KeyboardEvent) => {
      const campo = e.target as HTMLInputElement;
      if (e.key !== "Enter" || e.defaultPrevented || campo.tagName !== "INPUT" || ["checkbox", "radio", "file", "button"].includes(campo.type)) return;
      e.preventDefault();
      if (passo < passos.length - 1 && !passos[passo].falta) ir(passo + 1);
    };
    return (
      <div className="cad-cel view-form" onKeyDown={comEnter}>
        <Passos
          nome={`${p.rota}:novo`}
          titulo={titulo}
          passos={passos}
          atual={passo}
          aoMudar={ir}
          aoVoltar={p.aoVoltar}
          aoConcluir={() => p.salvar()}
          rotuloConcluir={`Salvar ${cfg.nome}`}
          salvando={p.salvando}
          acoes={p.irCompleto ? [{ rotulo: "Ver formulário completo", icone: SquaresFour, aoTocar: p.irCompleto }] : undefined}
          saida={p.saida}
        />
      </div>
    );
  }

  // no cadastro novo o «Salvar e novo» fica escrito no fim de cada parte (só o ícone no alto não dizia o que fazia)
  const parteDe = (id: string, titulo: string, filhos: ReactNode): Parte => ({ id, titulo, conteudo: bloco(id, <>{filhos}{!p.id && salvarENovo}</>) });
  const comErro = new Set(Object.keys(p.erros).map((k) => PARTE_DO_ERRO.find(([re]) => re.test(k))?.[1] ?? "dados"));
  const partes: Parte[] = [
    parteDe("dados", "Dados gerais", p.secoes.dados),
    parteDe("endereco", "Endereços", p.secoes.enderecos),
    parteDe("contato", "Contatos", p.secoes.contatos),
    ...(p.rota === "transportadoras" ? [] : [parteDe("credito", p.rota === "clientes" ? "Crédito" : "Compras", p.secoes.condicoes)]),
    parteDe("anexos", "Complementos", p.secoes.complementos),
  ].map((x) => ({ ...x, comErro: comErro.has(x.id) }));
  return (
    <div className="cad-cel view-form">
      <FormularioPartes
        nome={`${p.rota}:${p.id ?? "completo"}`}
        titulo={titulo}
        subtitulo={p.id ? p.nome : undefined}
        aoVoltar={p.aoVoltar}
        acoes={p.irEtapas ? [{ rotulo: "Usar o passo a passo", icone: ListChecks, aoTocar: () => void p.irEtapas!().then(setPasso) }] : undefined}
        partes={partes}
        atual={parte}
        aoMudar={setParte}
        aoSalvar={() => p.salvar()}
        rotuloSalvar={`Salvar ${cfg.nome}`}
        salvando={p.salvando}
        falta={faltaNome ? { ...faltaNome, parte: "dados" } : null}
        saida={p.saida}
      />
    </div>
  );
}
