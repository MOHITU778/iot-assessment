import { DeviceDrawer } from "./components/DeviceDrawer";
import { DeviceMap } from "./components/DeviceMap";
import { StatusBar } from "./components/StatusBar";
import { useTelemetryStream } from "./hooks/useTelemetryStream";

export default function App() {
  useTelemetryStream();
  return (
    <div className="app">
      <StatusBar />
      <main className="content">
        <DeviceMap />
        <DeviceDrawer />
      </main>
    </div>
  );
}
