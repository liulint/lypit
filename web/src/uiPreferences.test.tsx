// @vitest-environment jsdom
import {afterEach,expect,it,vi} from "vitest";
import {cleanup,fireEvent,render,screen} from "@testing-library/react";
import {usePreference,oneOf} from "./uiPreferences";
afterEach(()=>{cleanup();vi.restoreAllMocks();localStorage.clear()});
it("keeps selection usable when local storage access is denied",()=>{
 vi.spyOn(Storage.prototype,"getItem").mockImplementation(()=>{throw new Error("denied")});
 vi.spyOn(Storage.prototype,"setItem").mockImplementation(()=>{throw new Error("denied")});
 function Example(){const [value,setValue]=usePreference("test","all",oneOf(["all","one"]));return <button onClick={()=>setValue("one")}>{value}</button>}
 render(<Example/>);fireEvent.click(screen.getByText("all"));expect(screen.getByText("one")).toBeTruthy();
});
