// Compile-time signatures only. The real PlayMaker.dll ships with the games.
namespace HutongGames.PlayMaker {
  public class NamedVariable { public string Name { get { return null; } set {} } }
  public class FsmFloat : NamedVariable { public float Value { get { return 0; } set {} } }
  public class FsmInt : NamedVariable { public int Value { get { return 0; } set {} } }
  public class FsmBool : NamedVariable { public bool Value { get { return false; } set {} } }
  public class FsmString : NamedVariable { public string Value { get { return null; } set {} } }
  public class FsmVariables {
    public static FsmVariables GlobalVariables { get { return null; } }
    public FsmFloat[] FloatVariables { get { return null; } set {} }
    public FsmInt[] IntVariables { get { return null; } set {} }
    public FsmBool[] BoolVariables { get { return null; } set {} }
    public FsmFloat FindFsmFloat(string n) { return null; }
    public FsmInt FindFsmInt(string n) { return null; }
    public FsmBool FindFsmBool(string n) { return null; }
    public FsmString FindFsmString(string n) { return null; } }
}
public class PlayMakerFSM : UnityEngine.MonoBehaviour {
  public string FsmName { get { return null; } set {} }
  public HutongGames.PlayMaker.FsmVariables FsmVariables { get { return null; } } }
