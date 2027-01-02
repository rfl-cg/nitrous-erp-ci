import { msgErroSimples } from "../../lib/erro";
import { SeloAssinaturaXML } from "../../ui/SeloAssinaturaXML";
import type { Schemas } from "@nitrous/api-client";
import { CheckCircle, FileCode, Warning } from "@phosphor-icons/react";
import { useQueryClient } from "@tanstack/react-query";
import { Link, useRouterState } from "@tanstack/react-router";
import { lazy } from "react";
import { useAcaoUnicaDaTela, useEstadoDaTela, VistaPorModo } from "../../lib/estado-da-tela";
import { api } from "../../lib/session";
import { AreaDeSoltar } from "../../ui/AreaDeSoltar";
import { Spinner, Switch, useToast } from "../../ui/ui";
import { ComprasTabs } from "../estoque/comum";
import type { Modelo } from "./comum";
import { contagem } from "../../lib/format";

export type Importacao = Schemas["ImportacaoResultado"];

type Op = { notas: boolean; clientes: boolean; produtos: boolean; fornecedores: boolean; transportadoras: boolean };

/**
 * Listas de origem de «Importar de notas fiscais (XML)» (`?cadastrar=`): só o cadastro daquela lista fica ligado
 * e o botão «Voltar para a lista» leva de volta a ela. Sem o parâmetro, todas as chaves começam ligadas.
 */
const ORIGENS: Record<string, { chave: keyof Op; voltar: string }> = {
  clientes: { chave: "clientes", voltar: "/cadastros/clientes" },
  fornecedores: { chave: "fornecedores", voltar: "/cadastros/fornecedores" },
  transportadoras: { chave: "transportadoras", voltar: "/cadastros/transportadoras" },
  produtos: { chave: "produtos", voltar: "/itens/produtos" },
};

function opcoesIniciais(origem?: (typeof ORIGENS)[string]): Op {
  if (!origem) return { notas: true, clientes: true, produtos: true, fornecedores: true, transportadoras: true };
  return { notas: false, clientes: false, produtos: false, fornecedores: false, transportadoras: false, [origem.chave]: true };
}

/** Envia vários XMLs de uma vez (campo "arquivos"). */
export async function enviarXMLs<T = Importacao>(path: string, arquivos: File[]): Promise<T> {
  return api.uploadVarios<T>(path, arquivos);
}

/** O que a lista de resultado precisa; a importação de NFS-e traz também sentido e avisos. */
export type ResultadoLista = {
  arquivos: number;
  importadas: number;
  duplicadas: number;
  erros: number;
  detalhes: {
    arquivo: string;
    status: string;
    mensagem: string;
    numero: number;
    verificacao_xml?: Schemas["VerificacaoXML"] | null;
    criados?: string[];
    avisos?: string[];
    sentido?: string;
  }[];
};

export function ResultadoImportacao({ r }: { r: ResultadoLista }) {
  return (
    <section className="fsec reveal" data-testid="resultado-importacao">
      <header>
        <h2>Resultado</h2>
        <p>
          {contagem(r.arquivos, "arquivo", "arquivos")}: {contagem(r.importadas, "importado", "importados")}, {contagem(r.duplicadas, "já existia", "já existiam")} na lista, {r.erros} com erro.
        </p>
      </header>
      <ul className="fis-res">
        {r.detalhes.map((d, i) => (
          <li key={i}>
            {d.status === "erro" ? <Warning className="ic" style={{ color: "var(--danger)" }} /> : <CheckCircle className="ic" style={{ color: d.status === "duplicada" ? "var(--text-3)" : "var(--success)" }} />}
            <div>
              <b>{d.arquivo}</b>
              {d.numero > 0 && <span className="pill-t">nº {d.numero}</span>}
              <small>{d.mensagem}</small>
              <SeloAssinaturaXML verificacao={d.verificacao_xml} motivo nfse={!!d.sentido} />
              {d.sentido && <span className="pill-t">{d.sentido === "tomada" ? "Tomada" : "Emitida"}</span>}
              {(d.avisos ?? []).map((a) => (
                <small key={a} style={{ color: "var(--warning, var(--text-2))" }}>
                  {a}
                </small>
              ))}
              {(d.criados?.length ?? 0) > 0 && <small>Criados: {d.criados?.join(" · ")}</small>}
            </div>
          </li>
        ))}
      </ul>
    </section>
  );
}

const ImportarXMLCelular = lazy(() => import("./celular/ImportarXMLCelular"));

export function ImportarXML({ modelo = 55 }: { modelo?: Modelo }) {
  return <VistaPorModo celular={<ImportarXMLCelular modelo={modelo} />} mesa={<ImportarXMLMesa modelo={modelo} />} />;
}

function ImportarXMLMesa({ modelo }: { modelo: Modelo }) {
  const x = useImportarXML(modelo);
  const { origem } = x;
  return (
    <>
      <div className="page-head reveal">
        <div>
          <div className="eyebrow">Compras</div>
          <h1>Importar XML</h1>
        </div>
        {origem && (
          <div className="actions">
            <Link to={origem.voltar} className="btn ghost">
              Voltar para a lista
            </Link>
          </div>
        )}
      </div>
      <ComprasTabs />
      <CorpoImportarXML x={x} />
    </>
  );
}

/** O envio dos XMLs: o que cadastrar junto, o envio e o resultado, iguais no computador e no celular. */
export function useImportarXML(modelo: Modelo) {
  const toast = useToast();
  const qc = useQueryClient();
  const cadastrar = useRouterState({ select: (s) => new URLSearchParams(s.location.search).get("cadastrar") });
  const origem = cadastrar && Object.hasOwn(ORIGENS, cadastrar) ? ORIGENS[cadastrar] : undefined;
  const [op, setOp] = useEstadoDaTela<Op>(`importar-xml:${cadastrar}:op`, () => opcoesIniciais(origem));
  const [res, setRes] = useEstadoDaTela<Importacao | null>(`importar-xml:${cadastrar}:resultado`, null);
  const { executar: enviar, ocupado: enviando } = useAcaoUnicaDaTela("importar-xml:envio", async (lista: FileList | File[] | null) => {
    const arquivos = Array.from(lista ?? []).filter((f) => /\.xml$/i.test(f.name));
    if (arquivos.length === 0) return toast("Selecione arquivos .xml.", "erro");
    if (arquivos.length > 50) return toast("Envie até 50 arquivos por vez.", "erro");
    if (arquivos.some((f) => f.size > 5 << 20)) return toast("Cada arquivo pode ter até 5 MB.", "erro");
    try {
      const q = new URLSearchParams(Object.entries(op).map(([k, v]) => [k, String(v)])).toString();
      const r = await enviarXMLs(`/fiscal/${modelo === 65 ? "nfce" : "nfe"}/importar-xml?${q}`, arquivos);
      setRes(r);
      qc.invalidateQueries({ queryKey: ["fiscal-notas"] });
      toast(`${contagem(r.importadas, "importado", "importados")}${r.erros ? ` · ${r.erros} com erro` : ""}`, r.erros ? "erro" : undefined);
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível enviar os arquivos."), "erro");
    }
  });
  return { origem, op, setOp, enviando, res, enviar };
}

export function CorpoImportarXML({ x, toque }: { x: ReturnType<typeof useImportarXML>; toque?: boolean }) {
  const { op, setOp, enviando, res, enviar } = x;
  const sw = (k: keyof typeof op, titulo: string, txt: string) => (
    <div className="cfg-row">
      <div>
        <b>{titulo}</b>
        <small>{txt}</small>
      </div>
      <Switch checked={op[k]} onChange={(v) => setOp({ ...op, [k]: v })} label={titulo} />
    </div>
  );
  return (
      <div className="form-body" style={{ maxWidth: 900 }}>
        <section className="fsec reveal">
          <header>
            <h2>Selecione o que cadastrar junto com as notas</h2>
            <p>Registros inexistentes no sistema são criados a partir dos dados do XML.</p>
          </header>
          {sw("notas", "Notas fiscais", "As NF-e que ainda não estão na lista.")}
          {sw("clientes", "Clientes", "Destinatários que não estão cadastrados.")}
          {sw("produtos", "Produtos", "Itens das notas que não estão cadastrados.")}
          {sw("fornecedores", "Fornecedores", "Destinatário de uma devolução de compra que não está cadastrado.")}
          {sw("transportadoras", "Transportadoras", "Transportadoras que não estão cadastradas.")}
        </section>
        <section className="fsec reveal">
          <header>
            <h2>Envie os XMLs das notas emitidas</h2>
            <p>NF-e de produto emitidas em outro sistema, em arquivos .xml. O envio inicia assim que os arquivos são selecionados.</p>
          </header>
          <AreaDeSoltar className="fis-drop" multiplo aceita=".xml,text/xml,application/xml" onArquivos={(a) => void enviar(a)} testidArquivo="arquivos-xml">
            {enviando ? <Spinner label="Enviando" /> : <FileCode className="ic" style={{ width: 28, height: 28 }} />}
            <b>{enviando ? "Enviando…" : toque ? "Selecionar arquivos" : "Solte os arquivos aqui ou clique para selecionar"}</b>
            Até 50 arquivos .xml por vez, de até 5 MB cada.
          </AreaDeSoltar>
        </section>
        {res && <ResultadoImportacao r={res} />}
        <section className="fsec reveal">
          <header>
            <h2>Veja como funciona</h2>
          </header>
          <ol style={{ margin: 0, paddingLeft: 18, color: "var(--text-2)" }}>
            <li>Selecione o que cadastrar.</li>
            <li>Envie os arquivos.</li>
            <li>Confira a lista de NF-e: as notas importadas entram como autorizadas e não podem ser editadas.</li>
          </ol>
          <div className="fis-banner" style={{ marginTop: 14, marginBottom: 0 }}>
            Nota recebida de um fornecedor deve ser registrada como compra, pela importação de XML de compras.
            <Link to="/fiscal/notas-compras" className="btn">
              Importar nota de compra
            </Link>
          </div>
        </section>
      </div>
  );
}
