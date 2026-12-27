// The part of PlayMaker that keeps the game's numbers.
using System.Linq;

namespace HutongGames.PlayMaker
{
    public class NamedVariable { public string Name { get; set; } }
    public class FsmFloat : NamedVariable { public float Value { get; set; } }
    public class FsmInt : NamedVariable { public int Value { get; set; } }
    public class FsmBool : NamedVariable { public bool Value { get; set; } }
    public class FsmString : NamedVariable { public string Value { get; set; } }

    public class FsmVariables
    {
        static readonly FsmVariables global = new FsmVariables();
        public static FsmVariables GlobalVariables { get { return global; } }
        public FsmFloat[] FloatVariables { get; set; }
        public FsmInt[] IntVariables { get; set; }
        public FsmBool[] BoolVariables { get; set; }
        public FsmVariables() { FloatVariables = new FsmFloat[0]; IntVariables = new FsmInt[0]; BoolVariables = new FsmBool[0]; }
        public FsmVariables Set(string name, float value)
        {
            FsmFloat old = FindFsmFloat(name);
            if (old != null) old.Value = value;
            else FloatVariables = FloatVariables.Concat(new[] { new FsmFloat { Name = name, Value = value } }).ToArray();
            return this;
        }
        public FsmFloat FindFsmFloat(string name) { return FloatVariables.FirstOrDefault(v => v.Name == name); }
        public FsmInt FindFsmInt(string name) { return IntVariables.FirstOrDefault(v => v.Name == name); }
        public FsmBool FindFsmBool(string name) { return BoolVariables.FirstOrDefault(v => v.Name == name); }
        public FsmString FindFsmString(string name) { return null; }
    }
}

public class PlayMakerFSM : UnityEngine.MonoBehaviour
{
    readonly HutongGames.PlayMaker.FsmVariables variables = new HutongGames.PlayMaker.FsmVariables();
    public string FsmName { get; set; }
    public HutongGames.PlayMaker.FsmVariables FsmVariables { get { return variables; } }
}
