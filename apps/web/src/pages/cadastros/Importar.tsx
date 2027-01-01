import { msgErro, msgErroSimples } from "../../lib/erro";
import { type Schemas } from "@nitrous/api-client";
import { ArrowLeft, CheckCircle, ClockCounterClockwise, CloudArrowUp, DownloadSimple, FileXls, Table, Warning } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { useState } from "react";
import { blobCsv } from "../../lib/csv";
import { dataHoraBR, salvarArquivo } from "../../lib/format";
import { api } from "../../lib/session";
import { AreaDeSoltar } from "../../ui/AreaDeSoltar";
import { Modal, Spinner, ThVazio, useToast } from "../../ui/ui";
import { useBaixarArquivo } from "../../ui/useBaixarArquivo";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { AvisoAtualizar } from "../../ui/ErroCarregar";
import { PAPEIS } from "./comum";

type LinhaPrevia = { linha: number; nome: string; valida: boolean; erros?: string[] | null } & Record<string, unknown>;
type Previa = { total: number; validas: number; invalidas: number; linhas: LinhaPrevia[]; documentos?: number; aviso?: string; aviso_numeracao?: string; aviso_linhas?: string };

/** Configuração do assistente: Cadastros e Itens usam o mesmo fluxo com rotas e colunas próprias. */
export type ImportCfg = {
  base: string; // ex.: "/clientes" (upload, histórico e modelo)
  rotaImportacao: "/importacoes" | "/importacoes-itens" | "/importacoes-financeiro" | "/importacoes-pedidos" | "/importacoes-leads"; // mapeamento e confirmação
  voltar: string;
  titulo: string;
  nome: string;
  plural: string;
  sub: string;
  colunas: { label: string; render: (l: LinhaPrevia) => React.ReactNode }[];
  chaves: string[][];
  /** Texto do botão da planilha modelo (padrão: «Baixar planilha modelo (3 exemplos)»). */
  modeloTexto?: string;
  /** Pedidos (V-02b): oferece «Renumerar na sequência» no passo das colunas. */
  renumerar?: boolean;
};

/** Relatório das linhas que ficaram de fora, para corrigir na planilha e importar de novo. */
function relatorioErros(erros: { linha: number; nome: string; erros: string[] }[]) {
  // blobCsv neutraliza a célula que viraria fórmula na planilha (= + - @, tab ou retorno no começo)
  return blobCsv([["Linha", "Nome", "Problemas"], ...erros.map((e) => [e.linha, e.nome, (e.erros ?? []).join(" ")])]);
}

/** Assistente de importação de Cadastros (clientes e fornecedores). */
export function Importar({ rota }: { rota: "clientes" | "fornecedores" }) {
  const cfg = PAPEIS[rota];
  return (
    <ImportarGenerico
      cfg={{
        base: `/${rota}`,
        rotaImportacao: "/importacoes",
        voltar: `/cadastros/${rota}`,
        titulo: cfg.titulo,
        nome: cfg.nome,
        plural: cfg.plural,
        sub: "Dados cadastrais, CPF ou CNPJ, contato e endereço.",
        colunas: [
          { label: "Documento", render: (l) => <span className="mono muted">{(l.documento as string) || "—"}</span> },
          { label: "Tipo", render: (l) => <span className="muted">{l.tipo as string}</span> },
          { label: "Cidade", render: (l) => <span className="muted">{(l.cidade as string) || "—"}</span> },
        ],
        chaves: [[rota], ["total"]],
      }}
    />
  );
}

/** Assistente de importação: envio → mapeamento → conferência → importação. */
export function ImportarGenerico({ cfg }: { cfg: ImportCfg }) {
  const toast = useToast();
  const { baixar, baixando } = useBaixarArquivo();
  const qc = useQueryClient();
  const [passo, setPasso] = useState(1);
  const [imp, setImp] = useState<Schemas["Importacao"] | null>(null);
  const [mapa, setMapa] = useState<Record<string, string>>({});
  const [previa, setPrevia] = useState<Previa | null>(null);
  const [res, setRes] = useState<Schemas["Importacao"] | null>(null);
  const [ocupado, setOcupado] = useState(false);
  const [hist, setHist] = useState(false);
  const [renumerar, setRenumerar] = useState(false);
  const [andamento, setAndamento] = useState<{ feitos: number; total: number } | null>(null);
  const historico = useQuery({ queryKey: [cfg.base, "importacoes"], enabled: hist, queryFn: () => api.call(api.client.GET(`${cfg.base}/importacoes` as "/clientes/importacoes")) });

  const enviar = async (file?: File) => {
    if (!file) return;
    setOcupado(true);
    try {
      const r = await api.upload<Schemas["Importacao"]>(`${cfg.base}/importacoes`, file);
      setImp(r);
      setMapa(r.mapeamento);
      setPasso(2);
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível ler o arquivo."), "erro");
    } finally {
      setOcupado(false);
    }
  };
  const conferir = async () => {
    if (!imp) return;
    setOcupado(true);
    try {
      const p = await api.call(api.client.PUT(`${cfg.rotaImportacao}/{id}/mapeamento` as "/importacoes/{id}/mapeamento", { params: { path: { id: imp.id } }, body: cfg.renumerar ? { mapeamento: mapa, renumerar } : { mapeamento: mapa } } as never));
      setPrevia(p as unknown as Previa);
      setPasso(3);
    } catch (e) {
      toast(msgErro(e, "Não foi possível conferir."), "erro");
    } finally {
      setOcupado(false);
    }
  };
  const confirmar = async () => {
    if (!imp) return;
    await executar(imp.id);
  };
  /** Confirma (ou continua) a importação; em partes (pedidos) repete até concluir, e cada parte já está gravada. */
  const executar = async (id: string) => {
    setOcupado(true);
    try {
      let r = await api.call(api.client.POST(`${cfg.rotaImportacao}/{id}/confirmar` as "/importacoes/{id}/confirmar", { params: { path: { id } } }));
      while (r.status === "importando") {
        setAndamento({ feitos: r.processadas, total: r.total_documentos });
        r = await api.call(api.client.POST(`${cfg.rotaImportacao}/{id}/confirmar` as "/importacoes/{id}/confirmar", { params: { path: { id } } }));
      }
      setHist(false);
      setAndamento(null);
      setRes(r);
      setPasso(4);
      for (const k of cfg.chaves) qc.invalidateQueries({ queryKey: k });
    } catch (e) {
      setAndamento(null);
      toast(msgErroSimples(e, "Não foi possível importar. Os registros já salvos são mantidos; importe novamente para continuar."), "erro");
    } finally {
      setOcupado(false);
    }
  };
  const modelo = () => baixar(`${cfg.base}/importacoes/modelo`, { falha: "Não foi possível baixar a planilha modelo." });

  const passos = [cfg.titulo, "Planilha", "Conferência", "Importação"];
  return (
    <>
      <div className="page-head reveal">
        <div>
          <div className="eyebrow">
            <Link to={cfg.voltar} className="back">
              <ArrowLeft className="ic sm" /> {cfg.titulo}
            </Link>
          </div>
          <h1>Importar {cfg.plural}</h1>
          <div className="sub">{cfg.sub}</div>
        </div>
        <div className="actions">
          <button className="btn" onClick={() => setHist(true)}>
            <ClockCounterClockwise className="ic" />
            Histórico
          </button>
        </div>
      </div>

      <ol className="stepper reveal" aria-label="Etapas">
        {passos.map((p, i) => (
          <li key={p} className={i + 1 < passo + 1 ? (i + 1 === passo ? "atual" : "feito") : ""}>
            <span>{i + 1 < passo ? <CheckCircle className="ic" weight="fill" /> : i + 1}</span>
            {p}
          </li>
        ))}
      </ol>

      {passo === 1 && (
        <div className="fsec reveal">
          <div className="import-grid">
            <div>
              <h2>Envie sua planilha</h2>
              <p className="muted">Pode ser o arquivo já utilizado por você. Não é necessário usar a planilha modelo.</p>
              <button className="btn ghost" onClick={modelo} disabled={baixando}>
                <DownloadSimple className="ic" />
                {cfg.modeloTexto ?? "Baixar planilha modelo (3 exemplos)"}
              </button>
            </div>
            <AreaDeSoltar className="dropzone" classeSobre="over" aceita=".xlsx,.xls,.csv" onArquivos={(f) => enviar(f[0])} testidArquivo="arquivo-importacao">
              {ocupado ? <Spinner /> : <CloudArrowUp className="ic" style={{ width: 28, height: 28 }} />}
              <div>
                <b>Arraste a planilha para cá</b>
                <small>Arquivo .xlsx, .xls ou .csv de até 10 MB</small>
              </div>
              <span className="btn primary">
                <FileXls className="ic" />
                Selecionar arquivo
              </span>
            </AreaDeSoltar>
          </div>
          <ol className="how">
            <li>
              <b>Envio da planilha</b> no formato atual, com os nomes de coluna utilizados.
            </li>
            <li>
              <b>Identificação das colunas</b> e vínculo automático ao campo correto do cadastro.
            </li>
            <li>
              <b>Conferência e importação.</b> Nada é importado sem a sua confirmação.
            </li>
          </ol>
        </div>
      )}

      {passo === 2 && imp && (
        <div className="fsec reveal">
          <header>
            <h2>Vincule as colunas aos campos</h2>
            <p>
              {imp.arquivo} · {imp.total} linhas. As colunas reconhecidas já foram vinculadas; ajuste o que for necessário.
            </p>
          </header>
          <div className="map-list">
            {imp.colunas.map((c, i) => (
              <div className="map-row" key={c + i}>
                <div>
                  <b>{c}</b>
                  <small className="muted ell">{imp.amostra.map((l) => l[i]).filter(Boolean).slice(0, 2).join(" · ") || "vazio"}</small>
                </div>
                <Table className="ic muted" />
                <select className="mini" value={mapa[c] ?? ""} onChange={(e) => setMapa({ ...mapa, [c]: e.target.value })} aria-label={`Campo para ${c}`}>
                  <option value="">Não importar</option>
                  {imp.campos.map((f) => (
                    <option key={f.chave} value={f.chave} disabled={Object.entries(mapa).some(([k, v]) => v === f.chave && k !== c)}>
                      {f.nome}
                    </option>
                  ))}
                </select>
              </div>
            ))}
          </div>
          {cfg.renumerar && (
            <label className="it" style={{ display: "flex", gap: 8, alignItems: "center", marginTop: 12 }}>
              <input type="checkbox" checked={renumerar} onChange={(e) => setRenumerar(e.target.checked)} data-testid="renumerar" />
              Renumerar na sequência do sistema (mantém o número da planilha nas observações internas)
            </label>
          )}
          <div className="adv-foot">
            <button className="btn ghost" onClick={() => setPasso(1)}>
              Voltar
            </button>
            <button className="btn primary" onClick={conferir} disabled={ocupado} data-testid="conferir">
              {ocupado ? "Conferindo…" : "Conferir dados"}
            </button>
          </div>
        </div>
      )}

      {passo === 3 && previa && (
        <div className="fsec reveal">
          <header>
            <h2>Confira antes de importar</h2>
            <p>
              <b style={{ color: "var(--success)" }}>{previa.validas} prontas</b> · <b style={{ color: previa.invalidas ? "var(--danger)" : undefined }}>{previa.invalidas} com problema</b> (essas não serão importadas; corrija na planilha e importe novamente).
            </p>
          </header>
          {previa.aviso_linhas && <p className="muted" data-testid="aviso-linhas">{previa.aviso_linhas}</p>}
          {previa.aviso && <p className="muted" data-testid="aviso-previa">{previa.aviso}</p>}
          {previa.aviso_numeracao && <p className="erro-txt" data-testid="aviso-numeracao"><Warning className="ic sm" /> {previa.aviso_numeracao}</p>}
          <div className="table-wrap" style={{ maxHeight: 420, overflow: "auto" }}>
            <table aria-label="Confira antes de importar" className="previa-planilha" data-testid="previa-planilha">
              <thead>
                <tr>
                  <th>Linha</th>
                  <th>Nome</th>
                  {cfg.colunas.map((c) => (
                    <th key={c.label}>{c.label}</th>
                  ))}
                  <th>Situação</th>
                </tr>
              </thead>
              <tbody>
                {previa.linhas.map((l) => (
                  <tr key={l.linha} className={l.valida ? "" : "linha-erro"}>
                    <td className="num muted">{l.linha}</td>
                    <td>{l.nome || "—"}</td>
                    {cfg.colunas.map((c) => (
                      <td key={c.label}>{c.render(l)}</td>
                    ))}
                    <td>{l.valida ? <span className="status s-ok">OK</span> : <span className="erro-txt"><Warning className="ic sm" /> {(l.erros ?? []).join(" ")}</span>}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          <div className="adv-foot">
            <button className="btn ghost" onClick={() => setPasso(2)}>
              Voltar
            </button>
            <button className="btn primary" onClick={confirmar} disabled={ocupado || previa.validas === 0} data-testid="confirmar-importacao">
              {ocupado ? (andamento ? `Importando ${andamento.feitos} de ${andamento.total}…` : "Importando…") : `Importar ${previa.documentos ?? previa.validas} ${(previa.documentos ?? previa.validas) === 1 ? cfg.nome : cfg.plural}`}
            </button>
          </div>
        </div>
      )}

      {passo === 4 && res && (
        <div className="fsec reveal" style={{ textAlign: "center", padding: 40 }}>
          <CheckCircle className="ic" weight="fill" style={{ width: 40, height: 40, color: "var(--success)" }} />
          <h2 style={{ marginTop: 10 }}>{res.importados} importados</h2>
          {res.erros.length > 0 && <p className="muted">{res.erros.length} linhas não foram importadas por problemas nos dados.</p>}
          <div style={{ display: "flex", gap: 8, justifyContent: "center", marginTop: 16, flexWrap: "wrap" }}>
            {res.erros.length > 0 && (
              <button className="btn" onClick={() => salvarArquivo(relatorioErros(res.erros), `erros-${res.arquivo.replace(/\.[^.]+$/, "")}.csv`)} data-testid="baixar-erros">
                <DownloadSimple className="ic" />
                Baixar relatório de erros
              </button>
            )}
            <button className="btn" onClick={() => (setPasso(1), setImp(null), setPrevia(null), setRes(null))}>
              Importar outra planilha
            </button>
            <Link to={cfg.voltar} className="btn primary">
              Ver {cfg.plural}
            </Link>
          </div>
        </div>
      )}

      <Modal open={hist} onClose={() => setHist(false)} title="Histórico de importações" wide>
        <AvisoAtualizar q={historico} />
        <CorpoDaLista
          q={historico}
          oque="o histórico de importações"
          vazio={(historico.data ?? []).length === 0 ? <p className="muted">Nenhuma importação ainda.</p> : null}
        >
          <table aria-label="Histórico de importações">
            <thead>
              <tr>
                <th>Arquivo</th>
                <th>Data</th>
                <th>Linhas</th>
                <th>Importados</th>
                <th>Situação</th>
                <ThVazio />
              </tr>
            </thead>
            <tbody>
              {(historico.data ?? []).map((h) => (
                <tr key={h.id}>
                  <td>{h.arquivo}</td>
                  <td className="num muted">{dataHoraBR(h.criado_em)}</td>
                  <td className="num">{h.total}</td>
                  <td className="num">{h.importados}</td>
                  <td>{h.status === "concluida" ? <span className="status s-ok">Concluída</span> : h.status === "importando" ? <span className="status s-draft">Parcial ({h.processadas} de {h.total_documentos})</span> : <span className="status s-draft">Não concluída</span>}</td>
                  <td>{h.status === "importando" && <button className="btn" onClick={() => executar(h.id)} disabled={ocupado} data-testid="continuar-importacao">Continuar</button>}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </CorpoDaLista>
      </Modal>
    </>
  );
}
