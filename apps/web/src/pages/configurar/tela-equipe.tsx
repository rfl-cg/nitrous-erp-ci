import { ApiError } from "@nitrous/api-client";
import { ChatCircle, CheckCircle, EnvelopeSimple, Plus, UsersThree } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { errosDoConvite, convidarFuncionario } from "../../lib/convite-funcionario";
import { msgErroLocal } from "../../lib/erro";
import { digits } from "../../lib/format";
import { api, useCan } from "../../lib/session";
import { emailValido } from "../../lib/validacao";
import { EmailInput } from "../../ui/EmailInput";
import { ErroOpcoes } from "../../ui/ErroCarregar";
import { Button, useToast } from "../../ui/ui";
import { Corpo, Rodape, semPermissao, Seta, TelaSemPermissao, useTelaSuja, type Ctx } from "./comum";
import "./telas-dia.css";

// ONB-02 · tela 9 «Sua equipe»: o convite do cadastro de funcionários (o mesmo do primeiro acesso), por e-mail ou pelo
// WhatsApp da empresa. Os grupos sugeridos pelo ramo são os modelos do sistema (PERM-23); o grupo só é criado quando
// alguém é convidado para ele.
const ICONE = <UsersThree className="ic" />;
const TITULO = "Equipe da empresa";

export function TelaEquipe({ ctx }: { ctx: Ctx }) {
  if (semPermissao(ctx.status, "equipe")) return <TelaSemPermissao ctx={ctx} id="equipe" icone={ICONE} titulo={TITULO} />;
  return <Equipe ctx={ctx} />;
}

type Enviado = { nome: string; destino: string; grupo: string; naoSaiu?: boolean };

function Equipe({ ctx }: { ctx: Ctx }) {
  const can = useCan();
  const qc = useQueryClient();
  const toast = useToast();
  const grupos = useQuery({ queryKey: ["grupos"], queryFn: () => api.call(api.client.GET("/grupos-acesso")) });
  const modelos = useQuery({ queryKey: ["acesso-modelos"], enabled: can("config.grupos"), queryFn: () => api.call(api.client.GET("/acesso/modelos")) });
  const vazio = () => ({ nome: "", email: "", whatsapp: "", grupo: "", lojas: [ctx.loja] });
  const [via, setVia] = useState<"email" | "whatsapp">("email");
  const [conv, setConv] = useState(vazio);
  const [erros, setErros] = useState<Record<string, string>>({});
  const [enviados, setEnviados] = useState<Enviado[]>([]);
  const [enviando, setEnviando] = useState(false);

  // o modelo que a empresa já usou (ou um grupo com o mesmo nome) aparece como o próprio grupo: a pessoa vê o que escolhe
  const sugeridos = ctx.status.sugestoes.grupos.flatMap((chave) => {
    const m = modelos.data?.find((x) => x.chave === chave);
    if (!m) return [];
    const g = grupos.data?.find((x) => m.instancias.some((i) => i.grupo_id === x.id)) ?? grupos.data?.find((x) => x.nome === m.nome);
    return [g ? { valor: `g:${g.id}`, nome: g.nome, id: g.id } : { valor: `m:${chave}`, nome: m.nome, id: "" }];
  });
  const outros = (grupos.data ?? []).filter((g) => !sugeridos.some((s) => s.id === g.id));
  const nomeDoGrupo = (valor: string) => sugeridos.find((s) => s.valor === valor)?.nome ?? grupos.data?.find((g) => `g:${g.id}` === valor)?.nome ?? "";
  const preenchido = !!(conv.nome.trim() || conv.email.trim() || conv.whatsapp.trim());
  useTelaSuja(ctx, preenchido);

  const convidar = async () => {
    const f: Record<string, string> = {};
    if (conv.nome.trim().length < 2) f.conv_nome = "Informe o nome.";
    if (!emailValido(conv.email)) f.conv_email = "Informe um e-mail válido.";
    if (via === "whatsapp" && digits(conv.whatsapp).length < 10) f.conv_whatsapp = "Informe o número com DDD.";
    if (!conv.grupo) f.conv_grupo = "Selecione o grupo de acesso.";
    if (!conv.lojas.length) f.conv_lojas = "Selecione pelo menos uma loja.";
    setErros(f);
    if (Object.keys(f).length) return false;
    setEnviando(true);
    const grupo = nomeDoGrupo(conv.grupo);
    try {
      let grupoId = conv.grupo.slice(2);
      if (conv.grupo.startsWith("m:")) {
        grupoId = (await api.call(api.client.POST("/acesso/modelos/{chave}/instanciar", { params: { path: { chave: grupoId } }, body: {} }))).id;
        await Promise.all([qc.invalidateQueries({ queryKey: ["grupos"] }), qc.invalidateQueries({ queryKey: ["acesso-modelos"] })]);
        setConv((c) => ({ ...c, grupo: `g:${grupoId}` }));
      }
      const criado = await convidarFuncionario({ nome: conv.nome, email: conv.email, lojas: conv.lojas, grupo_id: grupoId, whatsapp: via === "whatsapp" ? conv.whatsapp : undefined });
      setEnviados((l) => [...l, { nome: conv.nome.trim(), destino: via === "whatsapp" ? conv.whatsapp.trim() : conv.email.trim().toLowerCase(), grupo, naoSaiu: criado.acesso.convite_nao_saiu }]);
      setConv(vazio());
      return true;
    } catch (e) {
      const campos = e instanceof ApiError ? errosDoConvite(e) : {};
      setErros(campos);
      if (!Object.keys(campos).length) toast(msgErroLocal(e, "Não foi possível enviar o convite. Tente novamente."), "erro");
      return false;
    } finally {
      setEnviando(false);
    }
  };

  const campo = (chave: "nome" | "email" | "whatsapp", rotulo: string, props: React.InputHTMLAttributes<HTMLInputElement>) => {
    const Entrada = chave === "email" ? EmailInput : "input";
    const idErro = erros[`conv_${chave}`] ? `cfg-conv-${chave}-erro` : undefined;
    return (
      <label className="cfg-fld">
        <span>{rotulo}</span>
        {/* o e-mail tem lista e aviso junto: o nome do campo fica só no título */}
        <Entrada className="cfg-in" autoComplete="off" aria-label={chave === "email" ? rotulo : undefined} aria-describedby={chave === "email" ? idErro : undefined} value={conv[chave]} aria-invalid={!!erros[`conv_${chave}`]} data-testid={`cfg-conv-${chave}`} onChange={(e) => setConv({ ...conv, [chave]: e.target.value })} {...props} />
        {idErro && <small className="cfg-err" id={idErro}>{erros[`conv_${chave}`]}</small>}
      </label>
    );
  };

  return (
    <section className="cfg-scr" data-s="equipe">
      <Corpo icone={ICONE} titulo={TITULO} lead="A pessoa recebe um link para criar a senha. Cada uma é incluída no grupo adequado, com as permissões já configuradas.">
        <form noValidate onSubmit={(e) => { e.preventDefault(); void convidar(); }}>
          <div className="cfg-seg cfg-via" role="group" aria-label="Forma de envio do convite">
            <button type="button" aria-pressed={via === "email"} onClick={() => setVia("email")} data-testid="cfg-via-email"><EnvelopeSimple className="ic" />E-mail</button>
            <button type="button" aria-pressed={via === "whatsapp"} onClick={() => setVia("whatsapp")} data-testid="cfg-via-whatsapp"><ChatCircle className="ic" />WhatsApp</button>
          </div>
          <div className="cfg-row2">
            {campo("nome", "Nome", {})}
            {campo("email", via === "whatsapp" ? "E-mail (para entrar no sistema)" : "E-mail", { type: "email", inputMode: "email", autoCapitalize: "none" })}
            {via === "whatsapp" && campo("whatsapp", "WhatsApp com DDD", { type: "tel", inputMode: "tel", placeholder: "(71) 90000-0000" })}
            <label className="cfg-fld">
              <span>Grupo de acesso</span>
              <select className="cfg-in" value={conv.grupo} aria-invalid={!!erros.conv_grupo} onChange={(e) => setConv({ ...conv, grupo: e.target.value })} data-testid="cfg-conv-grupo">
                <option value="">Selecione</option>
                {sugeridos.length > 0 && <optgroup label="Sugeridos para o seu ramo">{sugeridos.map((s) => <option key={s.valor} value={s.valor}>{s.nome}</option>)}</optgroup>}
                {outros.length > 0 && <optgroup label="Grupos da empresa">{outros.map((g) => <option key={g.id} value={`g:${g.id}`}>{g.nome}</option>)}</optgroup>}
              </select>
              {erros.conv_grupo && <small className="cfg-err">{erros.conv_grupo}</small>}
            </label>
          </div>
          <ErroOpcoes q={grupos} oque="os grupos de acesso" />
          <ErroOpcoes q={modelos} oque="os grupos sugeridos" />
          {ctx.me.lojas.length > 1 && (
            <fieldset className="cfg-lojas-conv">
              <legend>Lojas com acesso</legend>
              {ctx.me.lojas.map((l) => (
                <label key={l.id}>
                  <input type="checkbox" checked={conv.lojas.includes(l.id)} onChange={(e) => setConv({ ...conv, lojas: e.target.checked ? [...conv.lojas, l.id] : conv.lojas.filter((x) => x !== l.id) })} /> {l.nome}
                </label>
              ))}
              {erros.conv_lojas && <small className="cfg-err">{erros.conv_lojas}</small>}
            </fieldset>
          )}
          {via === "whatsapp" && <p className="cfg-hint">O link é enviado pelo WhatsApp da empresa. Se ainda não estiver conectado, conecte no próximo passo ou convide por e-mail.</p>}
          <Button type="submit" className="cfg-convidar" carregando={enviando} data-testid="cfg-conv-enviar"><Plus className="ic" />Convidar</Button>
        </form>
        <div aria-live="polite">
          {enviados.length > 0 && (
            <ul className="cfg-stl cfg-enviados" data-testid="cfg-enviados">
              {enviados.map((p, i) => (
                <li key={i}>
                  <span className="sti"><CheckCircle className="ic" /></span>
                  <span className="stt"><b>{p.nome}</b><small>{p.destino}</small>
                    {p.naoSaiu && <small className="cfg-err">O link não foi enviado pelo WhatsApp. Oriente a pessoa a usar «Esqueci a senha» na tela de acesso, ou defina uma senha no cadastro dela em Funcionários.</small>}
                  </span>
                  <span className={`cfg-tag ${p.naoSaiu ? "warn" : "mut"}`}>{p.naoSaiu ? "Link não enviado" : p.grupo}</span>
                </li>
              ))}
            </ul>
          )}
        </div>
      </Corpo>
      <Rodape ctx={ctx}>
        <span className="grow" />
        <Button type="button" className="primary xl" carregando={ctx.ocupado} onClick={() => void ctx.continuar(async () => (preenchido ? convidar() : true))} data-testid="cfg-continuar">Continuar<Seta /></Button>
      </Rodape>
    </section>
  );
}
