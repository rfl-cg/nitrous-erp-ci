import { msgErroLocal } from "../lib/erro";
import { acaoConflitoDeEdicao } from "../lib/versao-edicao";
import { TituloDaSecao } from "./configCabeca";
import { ApiError } from "@nitrous/api-client";
import { useEffect, useRef, useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { useNavigate, useRouterState } from "@tanstack/react-router";
import { api, useMe, useCan } from "../lib/session";
import { Spinner, useConfirm, useToast } from "../ui/ui";
import { ErroCarregar, estadoDaLista } from "../ui/ErroCarregar";
import { recortarLogo, useLogoDaLoja } from "../lib/logo";

export function Marca() {
 const {confirm,node}=useConfirm();
 const toast = useToast();
 const {data:me,isPending:carregando}=useMe();const can=useCan();const qc=useQueryClient();
 const [proporcao,setProporcao]=useState<"1:1"|"16:7">("1:1");const [erro,setErro]=useState("");const [ocupado,setOcupado]=useState(false);
 // SELETOR-63: «Logomarca» na tela de Lojas abre esta já na loja da linha (`?loja=`); sem ele, ou se não é uma loja sua, vale a atual
 const pedida=useRouterState({select:s=>(s.location.search as {loja?:string}).loja});
 const alvo=me?.lojas.find(l=>l.id===pedida)??me?.loja_atual;
 // trocar a loja no topo vale mais que o `?loja=` com que a tela abriu
 const nav=useNavigate();const atual=me?.loja_atual.id;const anterior=useRef(atual);
 useEffect(()=>{
  if(!atual)return;
  if(anterior.current&&anterior.current!==atual)void nav({to:"/configuracoes/marca",search:{} as never,replace:true});
  anterior.current=atual;
 },[atual,nav]);
 const loja=alvo?.id;
 const path=`/lojas/${loja}/logo`;
 const logo=useLogoDaLoja(loja);
 const {data,isPending}=logo;
 async function enviar(file?: File, versao = data?.atualizado_em) {
  if (!file) return;
  setOcupado(true);
  setErro("");
  try {
   const url = versao ? path + "?versao=" + encodeURIComponent(versao) : path;
   await api.upload(url, file, file.name, "PUT");
   await qc.invalidateQueries({ queryKey: ["logo"] });
  } catch (e) {
   if (e instanceof ApiError) {
    const acao = acaoConflitoDeEdicao(e);
    if (acao) {
     toast(e.message, "erro", acao);
     return;
    }
   }
   setErro(msgErroLocal(e, "Não foi possível enviar."));
  } finally {
   setOcupado(false);
  }
 }
 async function cortar(){if(!data?.imagem || !(await confirm("Cortar imagem?",`A imagem será recortada ao centro na proporção ${proporcao} e substituirá a atual.`,"Cortar")))return;
 try{void enviar(await recortarLogo(data.imagem,proporcao),data.atualizado_em)}catch(e){setErro(msgErroLocal(e, "Não foi possível recortar."))}
 }
 async function remover(){if(!(await confirm("Remover logomarca?","Os documentos da loja voltarão a aparecer sem logomarca.","Remover",true)))return;setOcupado(true);setErro("");try{await api.call(api.client.DELETE("/lojas/{id}/logo",{params:{path:{id:loja!}}}));await qc.invalidateQueries({queryKey:["logo"]})}catch(e){setErro(msgErroLocal(e, "Não foi possível remover."))}finally{setOcupado(false)}}
 if(carregando)return <Spinner/>;
 if(!can("config.empresa"))return <p>Você não tem permissão para alterar a marca da empresa.</p>;
 return <>{node}<TituloDaSecao titulo="Marca da empresa" mesa={<div className="page-head"><h1>Marca da empresa</h1></div>}/><section className="fsec" style={{padding:24,marginTop:24}}>
 <h2>Logomarca atual</h2><p>Personalize a loja {alvo?.nome}. PNG ou JPG, até 2 MB. A imagem aparece no topo do sistema e nos documentos da loja.</p>
 {erro&&<p role="alert">{erro}</p>}{isPending?<Spinner/>:estadoDaLista(logo,false)==="erro"?<ErroCarregar q={logo} oque="a logomarca"/>:data?.imagem?<img src={data.imagem} alt="Logomarca atual" style={{display:"block",maxWidth:"100%",width:240,height:120,objectFit:"contain",marginBottom:16}}/>:<p>Nenhuma logomarca enviada.</p>}
 <label style={{display:"block",minHeight:44}}>Selecionar imagem<input aria-label="Selecionar imagem" type="file" accept="image/png,image/jpeg" disabled={ocupado} onChange={e=>{void enviar(e.target.files?.[0]);e.target.value=""}} style={{display:"block",maxWidth:"100%",fontSize:16,minHeight:44}}/></label>
 {data?.imagem&&<div style={{display:"flex",flexWrap:"wrap",gap:8,marginTop:16}}><label style={{display:"flex",alignItems:"center",gap:8}}>Proporção do corte<select aria-label="Proporção do corte" value={proporcao} onChange={e=>setProporcao(e.target.value as "1:1"|"16:7")} style={{minHeight:44,fontSize:16}}><option value="1:1">Quadrado (1:1)</option><option value="16:7">Retangular (16:7)</option></select></label><button className="btn" disabled={ocupado} onClick={()=>void cortar()} style={{minHeight:44}}>Cortar imagem</button><button className="btn" disabled={ocupado} onClick={()=>void remover()} style={{minHeight:44}}>Remover logomarca</button></div>}
 </section></>;
}
