// Plays both games with the real mod: on foot, in the Satsuma, on foot, then in Winter Car's taxi, which is not a top object.
// Game.exe <Kojelauta.dll> <seconds for each step>
using System;
using System.Reflection;
using System.Threading;
using HutongGames.PlayMaker;
using MSCLoader;
using UnityEngine;

public class Drivetrain : MonoBehaviour
{
    public float rpm = 3210, maxRPM = 8000, throttle = .4f;
    public int gear = 3;
    int neutral = 1;
    public int Neutral { get { return neutral; } }
}

static class Program
{
    static Mod mod;

    static FsmVariables Fsm(GameObject o) { PlayMakerFSM f = o.Add<PlayMakerFSM>(); f.FsmName = "Data"; return f.FsmVariables; }

    static void Play(string step, float seconds)
    {
        Console.WriteLine(step);
        for (float t = 0; t < seconds; t += .05f)
        {
            Time.now += .05f;
            mod.Functions[Mod.Setup.Update]();
            Thread.Sleep(50);
        }
    }

    static void Load(Game game)
    {
        ModLoader.Playing = game;
        mod.Functions[Mod.Setup.OnLoad]();
    }

    static void Main(string[] args)
    {
        float seconds = float.Parse(args[1]);
        mod = (Mod)Activator.CreateInstance(Assembly.LoadFrom(args[0]).GetType("Kojelauta"));
        mod.ModSetup();
        FsmVariables global = FsmVariables.GlobalVariables;
        global.Set("PlayerThirst", 41).Set("PlayerMoney", 3000).Set("EngineTemp", 83).Set("ClockHours", 13).Set("ClockMinutes", 7);
        global.BoolVariables = new[] { new FsmBool { Name = "PlayerSeatbeltsOn" } };

        GameObject player = new GameObject("PLAYER", null);
        GameObject satsuma = new GameObject("SATSUMA(557kg, 248)", null);
        satsuma.Add<Drivetrain>();
        satsuma.Add<Rigidbody>().velocity = new Vector3 { x = 20 };
        Fsm(new GameObject("MechanicalWear", satsuma)).Set("WearAlternator", 77).Set("WearPiston1", 12).Set("Other", float.NaN);
        Fsm(new GameObject("Database/DatabaseMechanics/FuelTank", null)).Set("FuelLevel", 18).Set("MaxCapacity", 36);

        GameObject taxi = new GameObject("MACHTWAGEN", new GameObject("TAXIJOB", new GameObject("JOBS", null)));
        taxi.Add<Drivetrain>().gear = 0;
        taxi.Add<Rigidbody>().velocity = new Vector3 { x = -2 };
        Fsm(new GameObject("FuelTank", taxi)).Set("FuelLevel", 30).Set("MaxCapacity", 60);
        Fsm(new GameObject("Alternator(VINXX)", new GameObject("VINP_Alternator", taxi))).Set("Wear", 55);

        Load(Game.MySummerCar);
        Play("on foot", seconds);
        player.transform.parent = new GameObject("CameraPivot", satsuma).transform;
        Play("in the Satsuma", seconds);
        player.transform.parent = null;
        Play("on foot again", seconds);
        Load(Game.MyWinterCar);
        player.transform.parent = new GameObject("Pivot", taxi).transform;
        Play("in the taxi", seconds * 3);
        Console.WriteLine("end");
    }
}
