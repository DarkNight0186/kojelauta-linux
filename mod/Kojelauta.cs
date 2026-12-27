// Kojelauta: sends live car data from My Summer Car / My Winter Car to the
// Kojelauta app on the same PC. Read-only: it never changes anything in the game.
using System;
using System.Collections.Generic;
using System.Globalization;
using System.Net;
using System.Net.Sockets;
using System.Reflection;
using System.Text;
using HutongGames.PlayMaker;
using MSCLoader;
using UnityEngine;

[assembly: AssemblyTitle("Kojelauta")]
[assembly: AssemblyDescription("Live gauges and car condition on your phone")]
[assembly: AssemblyTrademark("Contains AI generated code")]
[assembly: AssemblyVersion("1.0.0.0")]
[assembly: AssemblyFileVersion("1.0.0.0")]
[assembly: System.Runtime.InteropServices.Guid("5d0f5c52-6c0b-4a37-9a0e-3a6f0e2b7c41")]

public class Kojelauta : Mod
{
    public override string ID { get { return "Kojelauta"; } }
    public override string Name { get { return "Kojelauta"; } }
    public override string Author { get { return "DarkNight0186"; } }
    public override string Version { get { return "1.0.0"; } }
    public override string Description { get { return "Live gauges and car condition on your phone. Contains AI generated code."; } }
    public override Game SupportedGames { get { return Game.MySummerCar_And_MyWinterCar; } }

    const int Port = 47800;
    const int MaxPacket = 48000;
    static readonly string[] TempNames = { "EngineTemp", "CoolantTemp", "WaterTemp", "EngineTemperature" };
    static readonly string[] NeedNames = { "PlayerThirst", "PlayerHunger", "PlayerStress", "PlayerUrine", "PlayerFatigue", "PlayerDirtiness" };

    class Part { public string Label, Var; public FsmFloat Value; }

    UdpClient udp;
    string game;
    GameObject player;
    Transform car, lastParent;
    Component drivetrain;
    Rigidbody body;
    FsmFloat fuel, fuelCap, temp;
    readonly List<Part> parts = new List<Part>();
    float nextFast, nextSlow, nextParts, nextScan, nextFind;
    bool warned;

    public override void ModSetup()
    {
        SetupFunction(Setup.OnLoad, Loaded);
        SetupFunction(Setup.Update, Tick);
    }

    void Loaded()
    {
        game = ModLoader.CurrentGame == Game.MyWinterCar ? "mwc" : "msc";
        player = null; warned = false;
        nextFast = nextSlow = nextParts = nextScan = nextFind = 0;
        ClearCar();
        try
        {
            if (udp != null) udp.Close();
            udp = new UdpClient(new IPEndPoint(IPAddress.Loopback, 0));
            udp.Connect(new IPEndPoint(IPAddress.Loopback, Port));
            ModConsole.Print("Kojelauta: ready");
        }
        catch (Exception e) { udp = null; ModConsole.Error("Kojelauta: no network socket: " + e.Message); }
    }

    void ClearCar()
    {
        car = null; drivetrain = null; body = null;
        fuel = fuelCap = temp = null;
        parts.Clear();
    }

    void Tick()
    {
        if (udp == null) return;
        float now = Time.realtimeSinceStartup;
        if (now < nextFast) return;
        nextFast = now + 0.05f;
        try
        {
            FindCar(now);
            SendCar();
            if (now >= nextSlow) { nextSlow = now + 1f; SendPlayer(); CheckRequests(); }
            if (now >= nextParts) { nextParts = now + 2f; SendParts(); }
        }
        catch (Exception e)
        {
            if (!warned) { warned = true; ModConsole.Error("Kojelauta: " + e); }
            nextFast = now + 1f;
        }
    }

    // While driving, the game parents PLAYER somewhere inside the car. The car is not
    // always the top object (the taxi sits in JOBS/TAXIJOB), so walk up to the Drivetrain.
    void FindCar(float now)
    {
        if (player == null)
        {
            if (now < nextFind) return;
            nextFind = now + 2f;
            player = GameObject.Find("PLAYER");
            if (player == null) return;
        }
        if (car != null && player.transform.parent == lastParent) { MaybeScan(now); return; }
        lastParent = player.transform.parent;
        Transform root = lastParent;
        while (root != null && root.GetComponent("Drivetrain") == null) root = root.parent;
        if (root == null)
        {
            if (car != null) ClearCar();
            return;
        }
        if (root != car)
        {
            ClearCar();
            car = root;
            drivetrain = root.GetComponent("Drivetrain");
            body = root.GetComponent("Rigidbody") as Rigidbody;
            nextScan = 0;
        }
        MaybeScan(now);
    }

    // Parts can be swapped while playing, so look again now and then.
    void MaybeScan(float now)
    {
        if (now >= nextScan) { nextScan = now + 30f; Scan(); }
    }

    void Scan()
    {
        FsmFloat newFuel = null, newCap = null, newTemp = null, cap = null;
        int tempRank = int.MaxValue;
        parts.Clear();
        Dictionary<string, bool> seen = new Dictionary<string, bool>();
        PlayMakerFSM[] all = car.gameObject.GetComponentsInChildren<PlayMakerFSM>(true);
        for (int i = 0; i < all.Length; i++)
        {
            if (all[i] == null || all[i].FsmVariables == null) continue;
            FsmFloat[] vars = all[i].FsmVariables.FloatVariables;
            if (vars == null) continue;
            FsmFloat localFuel = null, localCap = null;
            for (int j = 0; j < vars.Length; j++)
            {
                if (vars[j] == null || vars[j].Name == null) continue;
                string n = vars[j].Name;
                if (n == "FuelLevel") localFuel = vars[j];
                else if (n == "MaxCapacity") localCap = vars[j];
                int rank = Array.IndexOf(TempNames, n);
                if (rank >= 0 && rank < tempRank) { tempRank = rank; newTemp = vars[j]; }
                if (!IsPart(n) || parts.Count >= 150) continue;
                string label = PartLabel(all[i].transform, n);
                string key = label + "|" + n;
                if (seen.ContainsKey(key)) continue;
                seen[key] = true;
                Part p = new Part(); p.Label = label; p.Var = n; p.Value = vars[j];
                parts.Add(p);
            }
            if (localFuel != null && newFuel == null) { newFuel = localFuel; newCap = localCap; }
            if (localCap != null && all[i].name != null && all[i].name.IndexOf("Fuel", StringComparison.OrdinalIgnoreCase) >= 0) cap = localCap;
        }
        bool ownCar = car.name.StartsWith("SATSUMA") || car.name.StartsWith("CORRIS");
        if (newFuel == null && ownCar)
        {
            // The Satsuma keeps its tank in the parts database, not on the car.
            GameObject tank = GameObject.Find("Database/DatabaseMechanics/FuelTank");
            PlayMakerFSM f = tank == null ? null : tank.GetComponent("PlayMakerFSM") as PlayMakerFSM;
            if (f != null) { newFuel = f.FsmVariables.FindFsmFloat("FuelLevel"); newCap = f.FsmVariables.FindFsmFloat("MaxCapacity"); }
        }
        FsmFloat global = ownCar && (newTemp == null || car.name.StartsWith("SATSUMA")) ? FsmVariables.GlobalVariables.FindFsmFloat("EngineTemp") : null;
        fuel = newFuel; fuelCap = newCap ?? cap; temp = global ?? newTemp;
    }

    static bool IsPart(string n)
    {
        return n.StartsWith("Wear") || n == "Dirt" || n == "OilLevel" || n == "OilContamination"
            || n.StartsWith("BrakeFluid") || n.StartsWith("ClutchFluid") || n == "CoolantLevel" || n == "WaterLevel";
    }

    static string PartLabel(Transform t, string var)
    {
        if (var.StartsWith("Wear") && var.Length > 4 && var != "WearBulb") return var.Substring(4);
        for (Transform p = t; p != null; p = p.parent)
            if (p.name.StartsWith("VINP_")) return p.name.Substring(5);
        return t.name;
    }

    void SendCar()
    {
        StringBuilder b = Begin("t");
        Str(b, "ver", Version);
        if (car != null)
        {
            Str(b, "car", car.name);
            if (body != null) Num(b, "spd", body.velocity.magnitude * 3.6f);
            Num(b, "rpm", Field("rpm")); Num(b, "max", Field("maxRPM"));
            Num(b, "gear", Field("gear")); Num(b, "neu", Field("neutral"));
            Num(b, "thr", Field("throttle"));
            if (fuel != null) Num(b, "fuel", fuel.Value);
            if (fuelCap != null) Num(b, "cap", fuelCap.Value);
            if (temp != null) Num(b, "temp", temp.Value);
        }
        Send(b);
    }

    readonly Dictionary<string, FieldInfo> fields = new Dictionary<string, FieldInfo>();
    float Field(string n)
    {
        FieldInfo f;
        if (!fields.TryGetValue(n, out f))
            fields[n] = f = drivetrain.GetType().GetField(n, BindingFlags.Instance | BindingFlags.Public | BindingFlags.NonPublic);
        if (f == null) return float.NaN;
        object v = f.GetValue(drivetrain);
        if (v is float) return (float)v;
        if (v is int) return (int)v;
        return float.NaN;
    }

    void SendPlayer()
    {
        FsmVariables g = FsmVariables.GlobalVariables;
        StringBuilder b = Begin("s");
        for (int i = 0; i < NeedNames.Length; i++) Global(b, g, NeedNames[i]);
        Global(b, g, "PlayerMoney"); Global(b, g, "ClockHours"); Global(b, g, "ClockMinutes"); Global(b, g, "AmbientTemperature");
        FsmInt day = g.FindFsmInt("GlobalDay"); if (day != null) Num(b, "GlobalDay", day.Value);
        FsmInt hour = g.FindFsmInt("GlobalHour"); if (hour != null) Num(b, "GlobalHour", hour.Value);
        FsmBool belt = g.FindFsmBool("PlayerSeatbeltsOn"); if (belt != null) Num(b, "belt", belt.Value ? 1 : 0);
        Send(b);
    }

    static void Global(StringBuilder b, FsmVariables g, string n)
    {
        FsmFloat f = g.FindFsmFloat(n);
        if (f != null) Num(b, n, f.Value);
    }

    void SendParts()
    {
        if (car == null) return;
        StringBuilder b = Begin("p");
        Str(b, "car", car.name);
        b.Append(",\"parts\":[");
        bool first = true;
        for (int i = 0; i < parts.Count; i++)
        {
            float v = parts[i].Value.Value;
            if (float.IsNaN(v) || float.IsInfinity(v)) continue;
            if (!first) b.Append(',');
            first = false;
            b.Append('['); Quote(b, parts[i].Label); b.Append(','); Quote(b, parts[i].Var); b.Append(',').Append(N(v)).Append(']');
        }
        b.Append(']');
        Send(b);
    }

    // The app can ask for a list of every number the game keeps for this car.
    // Only numbers and on/off values are included, never text.
    void CheckRequests()
    {
        while (udp.Available > 0)
        {
            IPEndPoint from = null;
            byte[] data;
            try { data = udp.Receive(ref from); } catch (SocketException) { return; }
            if (Encoding.ASCII.GetString(data) == "report") SendReport();
        }
    }

    void SendReport()
    {
        StringBuilder b = new StringBuilder();
        int n = 0;
        Dump(ref b, ref n, "GLOBAL", "", FsmVariables.GlobalVariables);
        if (car != null)
        {
            FieldInfo[] fs = drivetrain.GetType().GetFields(BindingFlags.Instance | BindingFlags.Public | BindingFlags.NonPublic);
            for (int i = 0; i < fs.Length; i++)
                if (fs[i].FieldType == typeof(float) || fs[i].FieldType == typeof(int) || fs[i].FieldType == typeof(bool))
                    Line(ref b, ref n, "DRIVETRAIN;" + car.name + ";" + fs[i].Name + ";" + Convert.ToString(fs[i].GetValue(drivetrain), CultureInfo.InvariantCulture));
            PlayMakerFSM[] all = car.gameObject.GetComponentsInChildren<PlayMakerFSM>(true);
            for (int i = 0; i < all.Length; i++)
                if (all[i] != null && all[i].FsmVariables != null) Dump(ref b, ref n, PathOf(all[i].transform), all[i].FsmName, all[i].FsmVariables);
        }
        Flush(b, n);
        StringBuilder end = Begin("re"); Num(end, "n", n + 1); Send(end);
    }

    void Dump(ref StringBuilder b, ref int n, string path, string fsm, FsmVariables v)
    {
        string head = path + ";" + fsm + ";";
        if (v.FloatVariables != null) foreach (FsmFloat x in v.FloatVariables) if (x != null) Line(ref b, ref n, head + x.Name + ";" + N(x.Value));
        if (v.IntVariables != null) foreach (FsmInt x in v.IntVariables) if (x != null) Line(ref b, ref n, head + x.Name + ";" + x.Value);
        if (v.BoolVariables != null) foreach (FsmBool x in v.BoolVariables) if (x != null) Line(ref b, ref n, head + x.Name + ";" + x.Value);
    }

    void Line(ref StringBuilder b, ref int n, string s)
    {
        b.Append(s).Append('\n');
        if (b.Length > 14000) { Flush(b, n); b = new StringBuilder(); n++; }
    }

    void Flush(StringBuilder text, int n)
    {
        StringBuilder b = Begin("r"); Num(b, "i", n); Str(b, "text", text.ToString()); Send(b);
    }

    static string PathOf(Transform t)
    {
        string s = t.name;
        for (Transform p = t.parent; p != null; p = p.parent) s = p.name + "/" + s;
        return s;
    }

    StringBuilder Begin(string kind)
    {
        StringBuilder b = new StringBuilder("{\"k\":\"").Append(kind).Append("\",\"g\":\"").Append(game).Append('"');
        return b;
    }

    void Send(StringBuilder b)
    {
        byte[] d = Encoding.UTF8.GetBytes(b.Append('}').ToString());
        if (d.Length > MaxPacket) return;
        try { udp.Send(d, d.Length); } catch (SocketException) { /* the app isn't running */ }
    }

    static string N(float v) { return v.ToString("0.###", CultureInfo.InvariantCulture); }
    static void Num(StringBuilder b, string k, float v)
    {
        if (float.IsNaN(v) || float.IsInfinity(v)) return;
        b.Append(",\"").Append(k).Append("\":").Append(N(v));
    }
    static void Str(StringBuilder b, string k, string v) { b.Append(",\"").Append(k).Append("\":"); Quote(b, v); }
    static void Quote(StringBuilder b, string s)
    {
        b.Append('"');
        for (int i = 0; i < s.Length; i++)
        {
            char c = s[i];
            if (c == '"' || c == '\\') b.Append('\\').Append(c);
            else if (c < ' ') b.Append("\\u").Append(((int)c).ToString("x4"));
            else b.Append(c);
        }
        b.Append('"');
    }
}
