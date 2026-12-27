// Compile-time signatures only. The real MSCLoader.dll is installed by the mod loader.
using System;
[assembly: System.Reflection.AssemblyVersion("1.4.2.410")]
namespace MSCLoader {
  public enum Game { MySummerCar = 1, MyWinterCar = 2, MySummerCar_And_MyWinterCar = 3 }
  public abstract class Mod {
    public abstract string ID { get; } public virtual string Name { get { return null; } }
    public abstract string Version { get; } public abstract string Author { get; }
    public virtual string Description { get; set; }
    public virtual Game SupportedGames { get { return Game.MySummerCar; } }
    public virtual void ModSetup() {}
    public enum Setup { OnNewGame, OnMenuLoad, PreLoad, OnLoad, PostLoad, OnSave, OnGUI, Update }
    public void SetupFunction(Setup t, Action f) {} }
  public class ModLoader { public static Game CurrentGame { get { return 0; } } }
  public class ModConsole { public static void Print(string s) {} public static void Error(string s) {} }
}
