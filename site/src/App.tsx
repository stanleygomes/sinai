import { Approve } from "./components/Approve";
import { StatusBar, TopBar } from "./components/Chrome";
import { Commands } from "./components/Commands";
import { Databases } from "./components/Databases";
import { Gate } from "./components/Gate";
import { Hero } from "./components/Hero";
import { Install } from "./components/Install";
import { Levels } from "./components/Levels";
import { Limits } from "./components/Limits";
import { Log } from "./components/Log";
import { Mcp } from "./components/Mcp";

export const App = () => (
  <>
    <TopBar />
    <main>
      <Hero />
      <Gate />
      <Approve />
      <Levels />
      <Log />
      <Mcp />
      <Databases />
      <Commands />
      <Limits />
      <Install />
    </main>
    <StatusBar />
  </>
);
