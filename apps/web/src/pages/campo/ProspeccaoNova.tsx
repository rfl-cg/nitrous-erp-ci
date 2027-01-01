import { msgErroLocal } from "../../lib/erro";
import { Camera, Crosshair, Image, MapPin, Sparkle } from "@phosphor-icons/react";
import { useCallback, useEffect, useRef, useState, type FormEvent } from "react";
import type { Schemas } from "@nitrous/api-client";
import { novoId } from "../../lib/id";
import { api } from "../../lib/session";
import { ApiError } from "@nitrous/api-client";
import { Mapa, type PontoMapa } from "../../ui/Mapa";
import { Input, useToast } from "../../ui/ui";
import { CamposExtrasInputs } from "../estoque/comum";
import { fotoParaJpeg, lerPosicao } from "./rota-local";
import "./crm-campo-f3.css";

type Entrada = Schemas["ProspeccaoInput"];

const portes = [["P", "1 caixa"], ["M", "2 a 4 caixas"], ["G", "5 ou mais"]] as const;
const etapas = ["Dados", "Local", "Foto"];
// A lista de ramos vem do servidor (mapa.ramos); esta só vale enquanto a configuração ainda não chegou (sem sinal).
const ramosOffline = ["Mercearia / minimercado", "Padaria", "Bar e lanchonete", "Atacado", "Outro"];

type CampoLido = "nome" | "telefone" | "ramo";
type Dados = { nome: string; telefone: string; porte: Entrada["porte"]; ramo: string; endereco: string; bairro: string };
type Leitura =
  | { estado: "ocioso" | "lendo" | "pendente" }
  | { estado: "vazia"; aviso: string }
  | { estado: "feita"; aplicados: Partial<Record<CampoLido, { antes: string; depois: string }>>; nomeLido?: string; cnpj?: string };

const avisosLeitura: Record<string, string> = {
  ia_desligada: "A leitura por IA está desativada no momento. Preencha manualmente.",
  teto_ia: "O limite de IA de hoje foi atingido. Preencha manualmente.",
  nada_legivel: "Não foi possível ler o letreiro nesta foto. Preencha manualmente.",
};
const rotulos: Record<CampoLido, string> = { nome: "nome", telefone: "telefone", ramo: "ramo" };

export function ProspeccaoNova({ mapa, inicial, online, aoSalvar, aoFechar, aoAbrir }: {
  mapa?: Schemas["MapaProspeccao"];
  inicial?: Entrada;
  online: boolean;
  aoSalvar: (entrada: Entrada) => Promise<void>;
  aoFechar: () => void;
  aoAbrir: (id: string) => void;
}) {
  const toast = useToast();
  const [etapa, setEtapa] = useState(0);
  const [dados, setDados] = useState<Dados>(() => ({
    nome: inicial?.nome ?? "", telefone: inicial?.telefone ?? "", porte: inicial?.porte ?? "P",
    ramo: inicial?.ramo ?? "", endereco: inicial?.endereco ?? "", bairro: inicial?.bairro ?? "",
  }));
  const [ponto, setPonto] = useState<PontoMapa | null>(inicial ? { lat: inicial.lat, lng: inicial.lng } : null);
  const [precisao, setPrecisao] = useState<number>();
  const [foto, setFoto] = useState(inicial?.foto ?? "");
  const [ocupado, setOcupado] = useState(false);
  const [aviso, setAviso] = useState("");
  const [vizinhas, setVizinhas] = useState<Schemas["Prospeccao"][]>([]);
  const [confirmado, setConfirmado] = useState(false);
  const [id] = useState(() => inicial?.id ?? novoId());
  const [extras, setExtras] = useState<Record<string, unknown>>(inicial?.campos_extras ?? {}); // campos personalizados da empresa (CRM-G15)
  const [cnpjLido, setCnpjLido] = useState(inicial?.cnpj ?? ""); // vai com o cadastro e pré-preenche «Virar cliente»
  const onlineAgora = useRef(online);
  onlineAgora.current = online;
  const tentativas = useRef(0); // leituras que falharam por rede com o sinal «de pé»: no máximo 2 repetições
  const dadosAtuais = useRef(dados);
  dadosAtuais.current = dados;
  const [leitura, setLeitura] = useState<Leitura>({ estado: "ocioso" });
  const tocados = useRef(new Set<CampoLido>()); // campos que a pessoa mexeu: a leitura da foto nunca os sobrescreve
  const lida = useRef(inicial?.foto ?? ""); // a foto já lida (ou a de um cadastro em revisão, que a pessoa já conferiu)
  const lendo = useRef(""); // a foto com leitura em andamento: o sinal voltando dispara os dois efeitos abaixo de uma vez
  const camera = useRef<HTMLInputElement>(null);
  const galeria = useRef<HTMLInputElement>(null);

  const digitar = (campo: CampoLido, valor: string) => {
    tocados.current.add(campo);
    setDados((d) => ({ ...d, [campo]: valor }));
  };

  // Lê a foto por IA e SUGERE nome, telefone e ramo (LX-06b). Só preenche o que a pessoa não digitou; sem sinal ou com a IA fora,
  // o cadastro segue normal (sem sinal, tenta de novo quando a rede voltar).
  const lerFoto = useCallback(async (imagem: string) => {
    if (lendo.current === imagem) return; // o servidor recusa (429) a segunda leitura ao mesmo tempo, e a recusa apagava a sugestão
    lendo.current = imagem;
    lida.current = imagem;
    setCnpjLido("");
    setLeitura({ estado: "lendo" });
    try {
      const r = await api.call(api.client.POST("/campo/prospeccoes/ler-fachada", { body: { foto: imagem } }));
      if (lida.current !== imagem) return; // trocou de foto no meio da leitura
      if (r.motivo) {
        setLeitura({ estado: "vazia", aviso: avisosLeitura[r.motivo] ?? (r.aviso ? `${r.aviso} Preencha manualmente.` : "Não foi possível ler a foto agora. Preencha manualmente.") });
        return;
      }
      const atual = dadosAtuais.current;
      const aplicados: Partial<Record<CampoLido, { antes: string; depois: string }>> = {};
      for (const campo of ["telefone", "ramo", "nome"] as const) {
        const lido = r[campo];
        if (lido && !tocados.current.has(campo) && !atual[campo].trim()) aplicados[campo] = { antes: atual[campo], depois: lido };
      }
      if (Object.keys(aplicados).length) setDados((d) => ({ ...d, ...Object.fromEntries(Object.entries(aplicados).map(([c, v]) => [c, v.depois])) }));
      const nomeLido = r.nome && !aplicados.nome && r.nome.toLowerCase() !== atual.nome.trim().toLowerCase() ? r.nome : undefined;
      if (r.cnpj) setCnpjLido(r.cnpj);
      tentativas.current = 0;
      setLeitura(Object.keys(aplicados).length || nomeLido || r.cnpj ? { estado: "feita", aplicados, nomeLido, cnpj: r.cnpj || undefined } : { estado: "vazia", aviso: avisosLeitura.nada_legivel });
    } catch (erro) {
      if (lida.current !== imagem) return;
      if (erro instanceof ApiError) setLeitura({ estado: "vazia", aviso: "Não foi possível ler a foto agora. Preencha manualmente." });
      else if (!onlineAgora.current || tentativas.current++ < 2) setLeitura({ estado: "pendente" }); // só espera o sinal quando ele caiu
      else setLeitura({ estado: "vazia", aviso: "Não foi possível ler a foto agora. Preencha manualmente." });
    } finally {
      if (lendo.current === imagem) lendo.current = "";
    }
  }, []);

  useEffect(() => {
    if (!foto || foto === lida.current) return;
    tentativas.current = 0;
    if (online) void lerFoto(foto);
    else setLeitura({ estado: "pendente" }); // a foto será lida quando o sinal voltar
  }, [foto, online, lerFoto]);

  useEffect(() => {
    if (online && leitura.estado === "pendente" && foto) void lerFoto(foto);
  }, [online, leitura.estado, foto, lerFoto]);

  function desfazerLeitura() {
    if (leitura.estado !== "feita") return;
    const { aplicados } = leitura;
    setDados((d) => {
      const novo = { ...d };
      for (const campo of Object.keys(aplicados) as CampoLido[]) if (d[campo] === aplicados[campo]!.depois) novo[campo] = aplicados[campo]!.antes;
      return novo;
    });
    setCnpjLido("");
    setLeitura({ estado: "ocioso" });
  }

  function usarNomeLido() {
    if (leitura.estado !== "feita" || !leitura.nomeLido) return;
    const lido = leitura.nomeLido;
    const antes = dados.nome;
    tocados.current.add("nome");
    setDados((d) => ({ ...d, nome: lido }));
    setLeitura({ ...leitura, nomeLido: undefined, aplicados: { ...leitura.aplicados, nome: { antes, depois: lido } } });
  }

  const dicaLeitura = (() => {
    if (leitura.estado === "lendo") return <p role="status" className="cp-nota ps-lido"><Sparkle className="ic" /> Lendo a foto…</p>;
    if (leitura.estado === "pendente") return <p role="status" className="cp-nota ps-lido">Sem conexão: a foto será lida após a reconexão. É possível preencher manualmente.</p>;
    if (leitura.estado === "vazia") return <p role="status" className="cp-nota ps-lido">{leitura.aviso}</p>;
    if (leitura.estado !== "feita") return null;
    const campos = Object.keys(leitura.aplicados) as CampoLido[];
    return <div className="ps-lido" role="status" data-testid="prospeccao-lido">
      <p><Sparkle className="ic" /> <b>Lido da foto</b>{campos.length ? `: ${campos.map((c) => rotulos[c]).join(", ")}. Confira antes de salvar.` : "."}</p>
      {leitura.cnpj && <p>CNPJ visto na fachada: {leitura.cnpj}. Ele é usado em «Converter em cliente».</p>}
      <div className="ps-acoes">
        {leitura.nomeLido && <button type="button" className="btn" onClick={usarNomeLido}>Usar o nome lido: {leitura.nomeLido}</button>}
        {campos.length > 0 && <button type="button" className="btn" onClick={desfazerLeitura}>Desfazer</button>}
      </div>
    </div>;
  })();

  async function gps() {
    setOcupado(true);
    try {
      const posicao = await lerPosicao(10000);
      if (typeof posicao === "object") {
        setPonto(posicao);
        setPrecisao(posicao.precisao_m);
        setConfirmado(false);
      } else {
        setAviso("Não foi possível obter o GPS. Você pode marcar o local no mapa.");
      }
    } finally {
      setOcupado(false);
    }
  }

  async function carregarFoto(arquivo?: File) {
    if (!arquivo) return;
    setOcupado(true);
    try {
      setFoto(await fotoParaJpeg(arquivo));
    } catch (erro) {
      toast(msgErroLocal(erro, "Não foi possível usar a imagem."), "erro");
    } finally {
      setOcupado(false);
    }
  }

  async function avancar(evento: FormEvent) {
    evento.preventDefault();
    setAviso("");
    if (etapa === 0) {
      if (!dados.nome.trim()) {
        setAviso("Informe o nome da fachada.");
        return;
      }
      setEtapa(1);
      return;
    }
    if (!ponto) return;
    setOcupado(true);
    try {
      if (etapa === 1) {
        if (online && !confirmado) {
          const perto = await api.call(api.client.GET("/campo/prospeccoes/proximas", { params: { query: ponto } }));
          const outras = perto.filter((p) => p.id !== id);
          setVizinhas(outras);
          if (outras.length) return;
        }
        setEtapa(2);
      } else if (foto) {
        await aoSalvar({ ...dados, lat: ponto.lat, lng: ponto.lng, id, foto, ...(cnpjLido ? { cnpj: cnpjLido } : {}), ...(Object.keys(extras).length ? { campos_extras: extras } : {}), confirmar_duplicidade: confirmado });
      }
    } catch (erro) {
      if (etapa === 1 && !(erro instanceof ApiError)) {
        setEtapa(2);
      } else {
        setAviso(msgErroLocal(erro, "Não foi possível salvar a prospecção."));
      }
    } finally {
      setOcupado(false);
    }
  }

  return (
    <form className="ps-form" onSubmit={(evento) => void avancar(evento)}>
      <h2>Nova prospecção</h2>
      <ol className="ps-etapas" aria-label="Etapas do cadastro">
        {etapas.map((nome, i) => <li key={nome} aria-current={i === etapa ? "step" : undefined}>{i + 1}. {nome}</li>)}
      </ol>
      {!online && <p role="status" className="cp-nota">Sem conexão. O cadastro fica no aparelho e a duplicidade é conferida após a reconexão.</p>}
      <div className="cp-card ps-campos">
        {etapa === 0 && <>
          <label>Nome da fachada<input className="in" required maxLength={160} value={dados.nome} onChange={(e) => digitar("nome", e.target.value)} /></label>
          <label>Telefone ou WhatsApp<Input className="in" kind="telefone" type="tel" maxLength={40} value={dados.telefone} onChange={(e) => digitar("telefone", e.target.value)} /></label>
          <fieldset><legend>Porte</legend><div className="ps-portes">
            {portes.map(([porte, descricao]) => <button type="button" className="btn" key={porte} aria-pressed={dados.porte === porte} onClick={() => setDados({ ...dados, porte })}><b>{porte}</b><small>{descricao}</small></button>)}
          </div></fieldset>
          <label>Ramo<select className="in" value={dados.ramo} onChange={(e) => digitar("ramo", e.target.value)}>
            <option value="">Selecione</option>
            {(mapa?.ramos?.length ? mapa.ramos : ramosOffline).map((ramo) => <option key={ramo}>{ramo}</option>)}
          </select></label>
          {leitura.estado === "feita" && dicaLeitura}
          <div className="op-extras" data-testid="prospeccao-extras"><CamposExtrasInputs entidade="prospeccao" valores={extras} onChange={setExtras} /></div>
        </>}
        {etapa === 1 && <>
          <button className="btn" type="button" disabled={ocupado} onClick={() => void gps()}><Crosshair className="ic" /> Usar minha localização</button>
          <Mapa pinos={ponto ? [{ ...ponto, id: "fachada" }] : []} trajeto={false} tilesUrl={mapa?.tiles_url ?? ""} pmtilesUrl={mapa?.pmtiles_url} atribuicao={mapa?.atribuicao ?? ""} altura={300} rotulo="Local da prospecção"
            aoClicar={(p) => { setPonto(p); setPrecisao(undefined); setConfirmado(false); setVizinhas([]); }} />
          <p className="cp-nota">{ponto ? <><MapPin className="ic" /> {ponto.lat.toFixed(5)}, {ponto.lng.toFixed(5)}{precisao != null ? ` · GPS com precisão de ${Math.round(precisao)} m` : ""}. Toque no mapa para ajustar.</> : "Use o GPS ou marque a fachada no mapa."}</p>
          <label>Endereço<input className="in" maxLength={200} value={dados.endereco} onChange={(e) => setDados({ ...dados, endereco: e.target.value })} /></label>
          <label>Bairro<input className="in" maxLength={100} value={dados.bairro} onChange={(e) => setDados({ ...dados, bairro: e.target.value })} /></label>
        </>}
        {etapa === 2 && <>
          <input ref={camera} type="file" accept="image/*" capture="environment" hidden onChange={(e) => void carregarFoto(e.target.files?.[0])} />
          <input ref={galeria} type="file" accept="image/*" hidden onChange={(e) => void carregarFoto(e.target.files?.[0])} data-testid="prospeccao-arquivo" />
          {foto && <img className="ps-foto" src={foto} alt="Prévia da foto da fachada" />}
          <button className="btn" type="button" disabled={ocupado} onClick={() => camera.current?.click()}><Camera className="ic" /> {foto ? "Tirar outra foto" : "Tirar foto da fachada"}</button>
          <button className="btn" type="button" disabled={ocupado} onClick={() => galeria.current?.click()}><Image className="ic" /> Selecionar da galeria</button>
          {dicaLeitura ?? <p className="cp-nota">A IA lê o nome e o telefone do letreiro e sugere no cadastro. Você confere antes de salvar.</p>}
        </>}
      </div>
      {etapa === 1 && vizinhas.length > 0 && <section className="cp-card ps-campos" aria-labelledby="ps-duplicidade">
        <h3 id="ps-duplicidade">Já existe uma prospecção perto</h3>
        <p>A até 50 m deste ponto.</p>
        {vizinhas.map((p) => <button key={p.id} type="button" className="btn" onClick={() => aoAbrir(p.id)}>Abrir {p.nome} · {p.loja}</button>)}
        <button className="btn" type="button" onClick={() => { setConfirmado(true); setVizinhas([]); setEtapa(2); }}>É outro local, continuar</button>
      </section>}
      {aviso && <p role="alert">{aviso}</p>}
      <div className="ps-acoes">
        <button type="button" className="btn" disabled={ocupado} onClick={() => etapa > 0 ? setEtapa(etapa - 1) : aoFechar()}>{etapa ? "Voltar" : "Cancelar"}</button>
        <button className="btn primary" disabled={ocupado || (etapa === 1 && !ponto) || (etapa === 2 && !foto)}>{etapa === 2 ? "Salvar prospecção" : "Continuar"}</button>
      </div>
    </form>
  );
}
