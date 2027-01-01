import { msgErroLocal } from "../../lib/erro";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { lazy, Suspense, useState, type FormEvent } from "react";
import type { Schemas } from "@nitrous/api-client";
import { linkWhatsApp, temWhatsApp } from "../../lib/whatsapp";
import { useImagemProtegida } from "../../lib/imagem";
import { api } from "../../lib/session";
import { Empty, Sheet, Spinner, useConfirm, useToast } from "../../ui/ui";
import { detalheNaoEncontrado, ErroCarregar, erroDoDetalhe, NaoEncontrado } from "../../ui/ErroCarregar";
import { textoExtra, useCamposExtras } from "../cadastros/FiltroCampoExtra";
import { linkNavegar, telefoneLink } from "./rota-local";
import { fmtData, fmtDataHoraSeg } from "../../lib/datas";

const PessoaForm = lazy(() => import("../cadastros/PessoaForm").then((m) => ({ default: m.PessoaForm })));
const eventos: Record<string, string> = {
  criada: "Cadastro criado", visita: "Visita registrada", sem_interesse: "Marcada sem interesse",
  reaberta: "Prospecção reaberta", encaminhada: "Encaminhada ao vendedor", convertida: "Convertida em cliente",
  contato_repetido: "Contato repetido (dados unificados nesta ficha)", cliente_existente: "Telefone ou e-mail já é de um cliente",
};
/** CRM-G10: de onde a ficha veio (a do campo é a única com foto e ponto no mapa). */
export const ORIGENS: Record<string, string> = { campo: "Campo", formulario: "Formulário do site", whatsapp: "WhatsApp", planilha: "Planilha", api: "Cadastro manual" };
const temPonto = (p: Schemas["Prospeccao"]) => p.lat !== 0 || p.lng !== 0;

function Foto({ id, nome }: { id: string; nome: string }) {
  const { url, erro } = useImagemProtegida(`/campo/prospeccoes/${id}/foto`);
  if (erro) return <p className="cp-nota">Foto indisponível.</p>;
  return url ? <img className="ps-foto" src={url} alt={`Fachada de ${nome}`} /> : null;
}

export function ProspeccaoDetalhe({ id, base, inicial, pendente, admin, online, podeEditar, podeConverter, aoFechar }: {
  id: string;
  base: string;
  inicial?: Schemas["Prospeccao"];
  /** cadastrada no aparelho e ainda na fila: o servidor não a conhece, então o 404 e o erro dele não valem */
  pendente?: boolean;
  admin: boolean;
  online: boolean;
  podeEditar: boolean;
  podeConverter: boolean;
  aoFechar: () => void;
}) {
  const qc = useQueryClient();
  const toast = useToast();
  const { confirm, node } = useConfirm();
  const [ocupado, setOcupado] = useState(false);
  const [encaminhar, setEncaminhar] = useState(false);
  const [converter, setConverter] = useState(false);
  const detalhe = useQuery({
    queryKey: ["prospeccao", "detalhe", id],
    queryFn: () => api.call(api.client.GET("/campo/prospeccoes/{id}", { params: { path: { id } } })),
    enabled: online,
    retry: false,
  });
  const vendedores = useQuery({
    queryKey: ["prospeccao", "vendedores"],
    queryFn: () => api.call(api.client.GET("/campo/prospeccoes/vendedores")),
    enabled: admin && encaminhar,
  });
  // erro-silencioso: só os campos personalizados do cartão; sem eles a prospecção aparece igual, sem a seção
  const defs = useCamposExtras("prospeccao", online).data ?? [];
  const p = detalhe.data ?? (!online ? inicial : undefined);
  if (!p) {
    if (online && !pendente && detalheNaoEncontrado(detalhe)) return <NaoEncontrado titulo="Prospecção não encontrada" text="Ela pode ter sido excluída ou pertencer a outra empresa." voltar={base} />;
    if (online && !pendente && erroDoDetalhe(detalhe)) return <ErroCarregar q={detalhe} oque="a prospecção" />;
    return detalhe.isFetching ? <div className="cp-centro"><Spinner /></div> : <Empty title="Ficha indisponível" text="Conecte-se para abrir a prospecção." />;
  }

  async function executar(acao: () => Promise<unknown>, mensagem: string, fechar = false) {
    setOcupado(true);
    try {
      await acao();
      toast(mensagem);
      void qc.invalidateQueries({ queryKey: ["prospeccao"] });
      void qc.invalidateQueries({ queryKey: ["campo", "rota"] });
      if (fechar) aoFechar();
    } catch (erro) {
      toast(msgErroLocal(erro, "Não foi possível concluir a ação."), "erro");
    } finally {
      setOcupado(false);
    }
  }

  function situacao(acao: Schemas["SituacaoProspeccaoInput"]["acao"], mensagem: string, fechar = false) {
    return executar(() => api.call(api.client.POST("/campo/prospeccoes/{id}/situacao", { params: { path: { id } }, body: { acao } })), mensagem, fechar);
  }

  function enviar(evento: FormEvent<HTMLFormElement>) {
    evento.preventDefault();
    const dados = new FormData(evento.currentTarget);
    void executar(async () => {
      await api.call(api.client.POST("/campo/prospeccoes/{id}/encaminhar", {
        params: { path: { id } },
        body: { vendedor_id: String(dados.get("vendedor")), por_na_rota: dados.has("rota"), recado: String(dados.get("recado") ?? "") },
      }));
      setEncaminhar(false);
    }, "Prospecção encaminhada.");
  }

  const extrasPreenchidos = defs.filter((c) => (p.campos_extras ?? {})[c.id] !== undefined);
  if (converter) return <Suspense fallback={<Spinner />}>
    <PessoaForm rota="clientes" embutido={{
      inicial: {
        nome: p.nome, telefone: p.telefone, ...(p.email ? { email: p.email } : {}),
        ...(p.cnpj ? { tipo_pessoa: "PJ" as const, documento: p.cnpj } : {}),
        ...(p.vendedor_id ? { vendedor_id: p.vendedor_id } : {}),
        ...(p.endereco || p.bairro || p.cidade ? { enderecos: [{ logradouro: p.endereco, bairro: p.bairro, principal: true, cep: "", numero: "", complemento: "", cidade: p.cidade, uf: p.uf }] } : {}),
      },
      aoFechar: () => setConverter(false),
      aoSalvar: () => { setConverter(false); void qc.invalidateQueries({ queryKey: ["prospeccao"] }); },
      salvar: (body) => api.call(api.client.POST("/campo/prospeccoes/{id}/cliente", { body, params: { path: { id } } })),
    }} />
  </Suspense>;

  return <div className="ps-ficha">
    {online && p.origem === "campo" && <Foto id={id} nome={p.nome} />}
    <div className="cp-card ps-campos">
      <h2>{p.nome}</h2>
      <span>{[p.endereco, p.bairro, [p.cidade, p.uf].filter(Boolean).join("/"), p.loja].filter(Boolean).join(" · ")}</span>
      {p.origem !== "campo" && <span data-testid="prospeccao-origem">Origem: {ORIGENS[p.origem] ?? p.origem}{p.email ? ` · ${p.email}` : ""}</span>}
      {p.mensagem && <p className="ps-recado">{p.mensagem}</p>}
      <span>Porte {p.porte}{p.ramo ? ` · ${p.ramo}` : ""} · {p.vendedor || "Sem vendedor"}</span>
      {extrasPreenchidos.map((c) => <span key={c.id} data-testid="prospeccao-extra">{c.nome}: {textoExtra(p.campos_extras?.[c.id])}</span>)}
      <span>{p.sem_interesse ? "Sem interesse" : p.visitado_em ? `Visitada em ${fmtData(p.visitado_em)}` : "Nunca visitada"}</span>
      <div className="ps-acoes">
        {p.telefone && <a className="btn" href={telefoneLink(p.telefone)}>Ligar</a>}
        {temWhatsApp(p.telefone) && <a className="btn" href={linkWhatsApp(p.telefone)} target="_blank" rel="noreferrer">WhatsApp</a>}
        {p.email && <a className="btn" href={`mailto:${p.email}`}>E-mail</a>}
        {temPonto(p) && <a className="btn" href={linkNavegar(p)} target="_blank" rel="noreferrer">Navegar</a>}
      </div>
    </div>
    {!online && <p className="cp-nota" role="status">Conecte-se para atualizar esta ficha.</p>}
    {online && (
      <div className="ps-acoes">
        {p.cliente_id ? <Link to={`/cadastros/clientes/${p.cliente_id}`} className="btn">Ver cliente</Link> : !p.sem_interesse && podeEditar && <>
          {podeConverter && <button type="button" className="btn primary" disabled={ocupado} onClick={() => setConverter(true)}>Converter em cliente</button>}
          <button type="button" className="btn" disabled={ocupado} onClick={() => void situacao("visita", "Visita registrada.")}>Registrar visita</button>
          <button type="button" className="btn" disabled={ocupado} onClick={async () => {
            if (await confirm("Marcar sem interesse?", "A prospecção sai do mapa de todas as lojas. O administrador pode reabrir.", "Marcar sem interesse")) await situacao("sem_interesse", "Prospecção marcada sem interesse.", true);
          }}>Sem interesse</button>
        </>}
        {admin && p.sem_interesse && <button type="button" className="btn" disabled={ocupado} onClick={() => void situacao("reaberta", "Prospecção reexibida no mapa.", true)}>Reabrir</button>}
        {admin && !p.sem_interesse && !p.cliente_id && <button type="button" className="btn" disabled={ocupado} onClick={() => setEncaminhar(true)}>Encaminhar para…</button>}
        {admin && <button type="button" className="btn danger" disabled={ocupado} onClick={async () => {
          if (await confirm("Excluir esta prospecção?", "A foto e o histórico serão removidos das duas lojas. Prefira «Sem interesse» se precisar reabrir depois.", "Excluir", true)) {
            await executar(() => api.call(api.client.DELETE("/campo/prospeccoes/{id}", { params: { path: { id } } })), "Prospecção excluída.", true);
          }
        }}>Excluir</button>}
      </div>
    )}
    {!!detalhe.data?.historico.length && <div className="cp-card ps-campos">
      <h3>Histórico</h3>
      <ul className="ps-historico">{detalhe.data.historico.map((evento, i) => <li key={`${evento.em}-${i}`}>
        <b>{eventos[evento.tipo] ?? evento.tipo}</b><small>{fmtDataHoraSeg(evento.em)}</small>{evento.recado && <p>{evento.recado}</p>}
      </li>)}</ul>
    </div>}
    {node}
    {encaminhar && <Sheet open onClose={() => setEncaminhar(false)} title="Encaminhar para…">
      <form className="ps-form" onSubmit={enviar}>
        <label>Para o vendedor<select className="in" name="vendedor" required defaultValue={p.vendedor_id ?? ""}>
          <option value="">Selecione</option>
          {vendedores.data?.map((v) => <option key={v.id} value={v.id}>{v.nome}</option>)}
        </select></label>
        {vendedores.isError && <p role="alert">Não foi possível carregar os vendedores.</p>}
        <label className="ps-check"><input type="checkbox" name="rota" defaultChecked /> Incluir na próxima rota do vendedor</label>
        <label>Mensagem<input className="in" name="recado" maxLength={500} /></label>
        <div className="ps-acoes"><button type="button" className="btn" disabled={ocupado} onClick={() => setEncaminhar(false)}>Cancelar</button><button className="btn primary" disabled={ocupado}>Encaminhar</button></div>
      </form>
    </Sheet>}
    {admin && p.sem_interesse && <Link className="btn ps-voltar" to={base}>Voltar à lista</Link>}
  </div>;
}
