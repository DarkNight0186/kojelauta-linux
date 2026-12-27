// The part of MSCLoader that a mod sees.
using System;
using System.Collections.Generic;
[assembly: System.Reflection.AssemblyVersion("1.4.2.410")]

namespace MSCLoader
{
    public enum Game { MySummerCar = 1, MyWinterCar = 2, MySummerCar_And_MyWinterCar = 3 }

    public abstract class Mod
    {
        public enum Setup { OnNewGame, OnMenuLoad, PreLoad, OnLoad, PostLoad, OnSave, OnGUI, Update }
        public readonly Dictionary<Setup, Action> Functions = new Dictionary<Setup, Action>();
        public abstract string ID { get; }
        public virtual string Name { get { return ID; } }
        public abstract string Version { get; }
        public abstract string Author { get; }
        public virtual string Description { get; set; }
        public virtual Game SupportedGames { get { return Game.MySummerCar; } }
        public virtual void ModSetup() { }
        public void SetupFunction(Setup type, Action function) { Functions[type] = function; }
    }

    public class ModLoader { public static Game Playing; public static Game CurrentGame { get { return Playing; } } }

    public class ModConsole
    {
        public static void Print(string text) { Console.WriteLine(text); }
        public static void Error(string text) { Console.WriteLine("ERROR " + text); }
    }
}
