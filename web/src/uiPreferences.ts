import {useEffect,useState} from "react";

const prefix="lypit.ui.v1.";
export function readPreference<T>(key:string,fallback:T,valid:(value:unknown)=>value is T):T{
 try{const value:unknown=JSON.parse(localStorage.getItem(prefix+key)||"null");return valid(value)?value:fallback}catch{return fallback}
}
export function usePreference<T>(key:string,fallback:T,valid:(value:unknown)=>value is T){
 const [value,setValue]=useState<T>(()=>readPreference(key,fallback,valid));
 useEffect(()=>{try{localStorage.setItem(prefix+key,JSON.stringify(value))}catch{/* Storage may be disabled or full. */}},[key,value]);
 return [value,setValue] as const;
}
export const isString=(value:unknown):value is string=>typeof value==="string";
export const oneOf=(values:readonly string[])=>(value:unknown):value is string=>isString(value)&&values.includes(value);
export const isBoolean=(value:unknown):value is boolean=>typeof value==="boolean";
