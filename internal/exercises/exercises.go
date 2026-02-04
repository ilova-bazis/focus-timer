package exercises

type Exercise struct {
	Name  string
	Steps []string
}

var List = []Exercise{
	{
		Name: "Standing Back Extension",
		Steps: []string{
			"Stand with feet hip-width apart.",
			"Place hands on your lower back.",
			"Gently lean back, looking slightly upward.",
			"Hold 5-10 seconds, repeat 3 times.",
		},
	},
	{
		Name: "Standing Pelvic Tilts",
		Steps: []string{
			"Stand tall with knees soft.",
			"Gently tuck pelvis under, then release.",
			"Keep the movement small and smooth.",
			"Repeat 8-10 times.",
		},
	},
	{
		Name: "Seated Cat-Cow",
		Steps: []string{
			"Sit tall with feet flat and hands on thighs.",
			"Inhale, arch your back and lift your chest.",
			"Exhale, round your spine and tuck your chin.",
			"Repeat slowly for 6-8 breaths.",
		},
	},
	{
		Name: "All-Fours Cat-Cow",
		Steps: []string{
			"Set hands under shoulders, knees under hips.",
			"Inhale, drop belly slightly and lift chest.",
			"Exhale, round your back and tuck chin.",
			"Repeat slowly for 6-8 breaths.",
		},
	},
	{
		Name: "Desk Child's Pose",
		Steps: []string{
			"Stand facing a desk or chair.",
			"Place hands on the surface and step back.",
			"Hinge at hips, let your back lengthen.",
			"Hold 20-30 seconds, breathe slowly.",
		},
	},
	{
		Name: "Hip Flexor Stretch",
		Steps: []string{
			"Step one foot forward into a short lunge.",
			"Keep your torso tall and pelvis level.",
			"Gently shift forward until you feel a stretch.",
			"Hold 20-30 seconds each side.",
		},
	},
	{
		Name: "Hamstring Chair Stretch",
		Steps: []string{
			"Place heel on a low chair or step.",
			"Keep knee straight and back long.",
			"Hinge forward slightly until you feel stretch.",
			"Hold 20-30 seconds each side.",
		},
	},
	{
		Name: "Glute Squeeze",
		Steps: []string{
			"Stand tall with feet hip-width apart.",
			"Gently squeeze glutes for 5 seconds.",
			"Relax fully, then repeat 8-10 times.",
		},
	},
	{
		Name: "Gentle Hip Circles",
		Steps: []string{
			"Stand tall and place hands on hips.",
			"Make small, slow circles with your hips.",
			"Go 5-6 circles each direction.",
		},
	},
}
